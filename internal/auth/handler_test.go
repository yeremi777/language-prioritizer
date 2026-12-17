package auth

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

type fakeUser struct {
	id, hash, firstName string
	lastName            *string
}
type fakeSession struct {
	userID  string
	expires time.Time
	revoked bool
}

type fakeStore struct {
	users    map[string]fakeUser
	sessions map[string]*fakeSession
}

func newFakeStore() *fakeStore {
	return &fakeStore{users: map[string]fakeUser{}, sessions: map[string]*fakeSession{}}
}

func (f *fakeStore) Register(ctx context.Context, u NewUser, digest []byte, expires time.Time) (string, error) {
	if _, ok := f.users[u.Email]; ok {
		return "", ErrEmailTaken
	}
	id := "user-" + u.Email
	f.users[u.Email] = fakeUser{id: id, hash: u.PasswordHash, firstName: u.FirstName, lastName: u.LastName}
	return id, f.CreateSession(ctx, id, digest, expires)
}

func (f *fakeStore) UpdateAccount(_ context.Context, userID string, change AccountChange) error {
	for email, u := range f.users {
		if u.id == userID {
			if change.FirstName != nil {
				u.firstName = *change.FirstName
			}
			if change.LastName.Set {
				u.lastName = change.LastName.Value
			}
			f.users[email] = u
		}
	}
	return nil
}

func (f *fakeStore) Credentials(_ context.Context, email string) (string, string, error) {
	u, ok := f.users[email]
	if !ok {
		return "", "", ErrNotFound
	}
	return u.id, u.hash, nil
}

func (f *fakeStore) CreateSession(_ context.Context, userID string, digest []byte, expires time.Time) error {
	f.sessions[hex.EncodeToString(digest)] = &fakeSession{userID: userID, expires: expires}
	return nil
}

func (f *fakeStore) Account(_ context.Context, userID string, digest []byte) (Account, error) {
	s, ok := f.sessions[hex.EncodeToString(digest)]
	if !ok || s.revoked || s.userID != userID || !time.Now().Before(s.expires) {
		return Account{}, ErrNotFound
	}
	for email, u := range f.users {
		if u.id == userID {
			return Account{UserID: userID, Email: email, FirstName: u.firstName, LastName: u.lastName, LearnerID: "learner-" + email}, nil
		}
	}
	return Account{}, ErrNotFound
}

func (f *fakeStore) RevokeSession(_ context.Context, userID string, digest []byte) error {
	if s, ok := f.sessions[hex.EncodeToString(digest)]; ok && s.userID == userID {
		s.revoked = true
	}
	return nil
}

var testSecret = []byte(strings.Repeat("k", 32))

type signIn struct {
	AccessToken string    `json:"access_token"`
	SessionHash string    `json:"session_hash"`
	ExpiresAt   time.Time `json:"expires_at"`
	User        struct {
		ID        string  `json:"id"`
		Email     string  `json:"email"`
		FirstName string  `json:"first_name"`
		LastName  *string `json:"last_name"`
	} `json:"user"`
}

func serve(t *testing.T, h http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func newServer(store *fakeStore) http.Handler {
	return httpx.Handler(nil, nil, NewHandler(store, testSecret).Register)
}

func decodeSignIn(t *testing.T, w *httptest.ResponseRecorder) signIn {
	t.Helper()
	var s signIn
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatalf("body %s: %v", w.Body.String(), err)
	}
	return s
}

func authHeaders(s signIn) map[string]string {
	return map[string]string{"Authorization": "Bearer " + s.AccessToken, "x-session-hash": s.SessionHash}
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %s: %v", w.Body.String(), err)
	}
	return body.Error.Code
}

func TestRegisterAndMe(t *testing.T) {
	store := newFakeStore()
	h := newServer(store)
	w := serve(t, h, "POST", "/api/v1/auth/register", `{"email":"  Owner@Example.COM ","password":"correct horse","first_name":"  Jack ","last_name":" Smith "}`, nil)
	if w.Code != 201 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	s := decodeSignIn(t, w)
	if s.User.Email != "owner@example.com" || s.User.FirstName != "Jack" || s.User.LastName == nil || *s.User.LastName != "Smith" || s.User.ID == "" || s.AccessToken == "" || len(s.SessionHash) != 64 {
		t.Fatalf("sign-in = %+v", s)
	}
	if d := time.Until(s.ExpiresAt); d < 30*24*time.Hour-time.Minute || d > 30*24*time.Hour {
		t.Fatalf("expires in %v", d)
	}
	if strings.Contains(store.users["owner@example.com"].hash, "correct horse") {
		t.Fatal("raw password was stored")
	}
	for digest := range store.sessions {
		if strings.Contains(digest, s.SessionHash) {
			t.Fatal("raw session identifier was stored")
		}
	}
	me := serve(t, h, "GET", "/api/v1/me", "", authHeaders(s))
	if me.Code != 200 || strings.TrimSpace(me.Body.String()) != `{"user":{"id":"user-owner@example.com","email":"owner@example.com","first_name":"Jack","last_name":"Smith"},"learner_id":"learner-owner@example.com"}` {
		t.Fatalf("me status=%d body=%s", me.Code, me.Body.String())
	}
	dup := serve(t, h, "POST", "/api/v1/auth/register", `{"email":"OWNER@example.com","password":"another password","first_name":"Other"}`, nil)
	if dup.Code != 409 || errorCode(t, dup) != "EMAIL_TAKEN" {
		t.Fatalf("duplicate status=%d body=%s", dup.Code, dup.Body.String())
	}
}

func TestRegisterValidation(t *testing.T) {
	h := newServer(newFakeStore())
	for _, tc := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"invalid email", `{"email":"not-an-email","password":"correct horse","first_name":"Owner"}`, 422, "VALIDATION_FAILED"},
		{"display name", `{"email":"Owner <owner@example.com>","password":"correct horse","first_name":"Owner"}`, 422, "VALIDATION_FAILED"},
		{"short password", `{"email":"owner@example.com","password":"1234567","first_name":"Owner"}`, 422, "VALIDATION_FAILED"},
		{"long password", `{"email":"owner@example.com","password":"` + strings.Repeat("p", 129) + `","first_name":"Owner"}`, 422, "VALIDATION_FAILED"},
		{"missing first name", `{"email":"owner@example.com","password":"correct horse"}`, 422, "VALIDATION_FAILED"},
		{"blank first name", `{"email":"owner@example.com","password":"correct horse","first_name":"   "}`, 422, "VALIDATION_FAILED"},
		{"long first name", `{"email":"owner@example.com","password":"correct horse","first_name":"` + strings.Repeat("n", 101) + `"}`, 422, "VALIDATION_FAILED"},
		{"blank last name", `{"email":"owner@example.com","password":"correct horse","first_name":"Owner","last_name":" "}`, 422, "VALIDATION_FAILED"},
		{"unknown field", `{"email":"owner@example.com","password":"correct horse","first_name":"Owner","learner_id":"x"}`, 400, "MALFORMED_JSON"},
		{"malformed", `{"email":`, 400, "MALFORMED_JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := serve(t, h, "POST", "/api/v1/auth/register", tc.body, nil)
			if w.Code != tc.status || errorCode(t, w) != tc.code {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
	for email, password := range map[string]string{"shortest@example.com": "12345678", "longest@example.com": strings.Repeat("ü", 128)} {
		w := serve(t, h, "POST", "/api/v1/auth/register", `{"email":"`+email+`","password":"`+password+`","first_name":"`+strings.Repeat("ü", 100)+`"}`, nil)
		if w.Code != 201 {
			t.Fatalf("password of %d characters: status=%d body=%s", len([]rune(password)), w.Code, w.Body.String())
		}
	}
}

func TestLogin(t *testing.T) {
	h := newServer(newFakeStore())
	registered := decodeSignIn(t, serve(t, h, "POST", "/api/v1/auth/register", `{"email":"owner@example.com","password":"correct horse","first_name":"Owner"}`, nil))
	w := serve(t, h, "POST", "/api/v1/auth/login", `{"email":" OWNER@example.com","password":"correct horse"}`, nil)
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	login := decodeSignIn(t, w)
	if login.User.ID != registered.User.ID || login.SessionHash == registered.SessionHash {
		t.Fatalf("login = %+v registered = %+v", login, registered)
	}
	wrong := serve(t, h, "POST", "/api/v1/auth/login", `{"email":"owner@example.com","password":"wrong horse"}`, nil)
	unknown := serve(t, h, "POST", "/api/v1/auth/login", `{"email":"nobody@example.com","password":"correct horse"}`, nil)
	if wrong.Code != 401 || unknown.Code != 401 || errorCode(t, wrong) != "INVALID_CREDENTIALS" || wrong.Body.String() != unknown.Body.String() {
		t.Fatalf("wrong=%d %s unknown=%d %s", wrong.Code, wrong.Body.String(), unknown.Code, unknown.Body.String())
	}
}

func TestGuardAndLogout(t *testing.T) {
	store := newFakeStore()
	h := newServer(store)
	owner := decodeSignIn(t, serve(t, h, "POST", "/api/v1/auth/register", `{"email":"owner@example.com","password":"correct horse","first_name":"Owner"}`, nil))
	other := decodeSignIn(t, serve(t, h, "POST", "/api/v1/auth/register", `{"email":"other@example.com","password":"correct horse","first_name":"Owner"}`, nil))
	second := decodeSignIn(t, serve(t, h, "POST", "/api/v1/auth/login", `{"email":"owner@example.com","password":"correct horse"}`, nil))
	expired, err := signToken(testSecret, owner.User.ID, time.Now().Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		headers map[string]string
	}{
		{"no headers", nil},
		{"no session", map[string]string{"Authorization": "Bearer " + owner.AccessToken}},
		{"no bearer", map[string]string{"x-session-hash": owner.SessionHash}},
		{"wrong scheme", map[string]string{"Authorization": "Basic " + owner.AccessToken, "x-session-hash": owner.SessionHash}},
		{"bad token", map[string]string{"Authorization": "Bearer " + owner.AccessToken + "x", "x-session-hash": owner.SessionHash}},
		{"expired token", map[string]string{"Authorization": "Bearer " + expired, "x-session-hash": owner.SessionHash}},
		{"unknown session", map[string]string{"Authorization": "Bearer " + owner.AccessToken, "x-session-hash": strings.Repeat("0", 64)}},
		{"session of another user", map[string]string{"Authorization": "Bearer " + owner.AccessToken, "x-session-hash": other.SessionHash}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := serve(t, h, "GET", "/api/v1/me", "", tc.headers)
			if w.Code != 401 || errorCode(t, w) != "UNAUTHENTICATED" {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
	if w := serve(t, h, "POST", "/api/v1/auth/logout", "", nil); w.Code != 401 {
		t.Fatalf("anonymous logout status=%d", w.Code)
	}
	if w := serve(t, h, "POST", "/api/v1/auth/logout", "", authHeaders(owner)); w.Code != 204 || w.Body.Len() != 0 {
		t.Fatalf("logout status=%d body=%s", w.Code, w.Body.String())
	}
	if w := serve(t, h, "GET", "/api/v1/me", "", authHeaders(owner)); w.Code != 401 {
		t.Fatalf("logged-out session status=%d", w.Code)
	}
	if w := serve(t, h, "GET", "/api/v1/me", "", authHeaders(second)); w.Code != 200 {
		t.Fatalf("other session status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestRegisterWithoutLastName(t *testing.T) {
	h := newServer(newFakeStore())
	w := serve(t, h, "POST", "/api/v1/auth/register", `{"email":"sukarno@example.com","password":"correct horse","first_name":"Sukarno"}`, nil)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"first_name":"Sukarno","last_name":null`) {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	login := serve(t, h, "POST", "/api/v1/auth/login", `{"email":"sukarno@example.com","password":"correct horse","first_name":"Sukarno"}`, nil)
	if login.Code != 400 || errorCode(t, login) != "MALFORMED_JSON" {
		t.Fatalf("login with a name field status=%d body=%s", login.Code, login.Body.String())
	}
}

func TestUpdateAccount(t *testing.T) {
	h := newServer(newFakeStore())
	owner := decodeSignIn(t, serve(t, h, "POST", "/api/v1/auth/register", `{"email":"owner@example.com","password":"correct horse","first_name":"Owner"}`, nil))
	for _, tc := range []struct {
		name, body string
		status     int
		want       string
	}{
		{"both", `{"first_name":" Jack ","last_name":"Smith"}`, 200, `"first_name":"Jack","last_name":"Smith"`},
		{"first only", `{"first_name":"Jackie"}`, 200, `"first_name":"Jackie","last_name":"Smith"`},
		{"clear last", `{"last_name":null}`, 200, `"first_name":"Jackie","last_name":null`},
		{"null first", `{"first_name":null}`, 422, `"VALIDATION_FAILED"`},
		{"blank first", `{"first_name":" "}`, 422, `"VALIDATION_FAILED"`},
		{"empty object", `{}`, 422, `"VALIDATION_FAILED"`},
		{"unknown field", `{"email":"x@example.com"}`, 400, `"MALFORMED_JSON"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := serve(t, h, "PATCH", "/api/v1/me", tc.body, authHeaders(owner))
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
	if w := serve(t, h, "GET", "/api/v1/me", "", authHeaders(owner)); !strings.Contains(w.Body.String(), `"first_name":"Jackie","last_name":null`) {
		t.Fatalf("me after updates = %s", w.Body.String())
	}
	if w := serve(t, h, "PATCH", "/api/v1/me", `{"first_name":"X"}`, nil); w.Code != 401 {
		t.Fatalf("anonymous patch status=%d", w.Code)
	}
}
