package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

const sessionLifetime = 30 * 24 * time.Hour

type store interface {
	Register(ctx context.Context, user NewUser, tokenHash []byte, expiresAt time.Time) (string, error)
	Credentials(ctx context.Context, email string) (string, string, error)
	CreateSession(ctx context.Context, userID string, tokenHash []byte, expiresAt time.Time) error
	Account(ctx context.Context, userID string, tokenHash []byte) (Account, error)
	RevokeSession(ctx context.Context, userID string, tokenHash []byte) error
	UpdateAccount(ctx context.Context, userID string, change AccountChange) error
}

type Handler struct {
	accounts store
	secret   []byte
}

func NewHandler(accounts store, secret []byte) Handler {
	return Handler{accounts: accounts, secret: secret}
}

func (h Handler) Register(mux httpx.Mux) {
	mux.HandleFunc("POST /api/v1/auth/register", h.register)
	mux.HandleFunc("POST /api/v1/auth/login", h.login)
	mux.HandleFunc("POST /api/v1/auth/logout", h.Require(h.logout))
	mux.HandleFunc("GET /api/v1/me", h.Require(h.me))
	mux.HandleFunc("PATCH /api/v1/me", h.Require(h.updateMe))
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type registration struct {
	Email     string  `json:"email"`
	Password  string  `json:"password"`
	FirstName string  `json:"first_name"`
	LastName  *string `json:"last_name"`
}

type accountPatch struct {
	FirstName httpx.Optional[string] `json:"first_name"`
	LastName  httpx.Optional[string] `json:"last_name"`
}

type userBody struct {
	ID        string  `json:"id"`
	Email     string  `json:"email"`
	FirstName string  `json:"first_name"`
	LastName  *string `json:"last_name"`
}

func newUserBody(a Account) userBody {
	return userBody{ID: a.UserID, Email: a.Email, FirstName: a.FirstName, LastName: a.LastName}
}

type signInBody struct {
	AccessToken string    `json:"access_token"`
	SessionHash string    `json:"session_hash"`
	ExpiresAt   time.Time `json:"expires_at"`
	User        userBody  `json:"user"`
}

type session struct {
	identifier string
	digest     []byte
	expiresAt  time.Time
}

var dummyPasswordHash = sync.OnceValues(func() (string, error) { return hashPassword("dummy password for unknown emails") })

func (h Handler) register(w http.ResponseWriter, r *http.Request) {
	input, ok := httpx.DecodeJSON[registration](w, r)
	if !ok {
		return
	}
	creds, ok := validCredentials(w, credentials{Email: input.Email, Password: input.Password})
	if !ok {
		return
	}
	firstName, ok := validName(w, "first_name", input.FirstName)
	if !ok {
		return
	}
	var lastName *string
	if input.LastName != nil {
		name, ok := validName(w, "last_name", *input.LastName)
		if !ok {
			return
		}
		lastName = &name
	}
	passwordHash, err := hashPassword(creds.Password)
	if err != nil {
		internalError(w, "hash password", err)
		return
	}
	s, err := newSession()
	if err != nil {
		internalError(w, "create session", err)
		return
	}
	account := Account{Email: creds.Email, FirstName: firstName, LastName: lastName}
	account.UserID, err = h.accounts.Register(r.Context(), NewUser{Email: creds.Email, PasswordHash: passwordHash, FirstName: firstName, LastName: lastName}, s.digest, s.expiresAt)
	if errors.Is(err, ErrEmailTaken) {
		httpx.WriteError(w, http.StatusConflict, "EMAIL_TAKEN", "Email is already registered.")
		return
	}
	if err != nil {
		internalError(w, "register", err)
		return
	}
	h.writeSignIn(w, http.StatusCreated, account, s)
}

func (h Handler) login(w http.ResponseWriter, r *http.Request) {
	decoded, ok := httpx.DecodeJSON[credentials](w, r)
	if !ok {
		return
	}
	input, ok := validCredentials(w, decoded)
	if !ok {
		return
	}
	userID, passwordHash, err := h.accounts.Credentials(r.Context(), input.Email)
	if errors.Is(err, ErrNotFound) {
		passwordHash, err = dummyPasswordHash()
		userID = ""
	}
	if err != nil {
		internalError(w, "load credentials", err)
		return
	}
	if !verifyPassword(passwordHash, input.Password) || userID == "" {
		httpx.WriteError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Email or password is incorrect.")
		return
	}
	s, err := newSession()
	if err == nil {
		err = h.accounts.CreateSession(r.Context(), userID, s.digest, s.expiresAt)
	}
	if err != nil {
		internalError(w, "create session", err)
		return
	}
	account, err := h.accounts.Account(r.Context(), userID, s.digest)
	if err != nil {
		internalError(w, "load account", err)
		return
	}
	h.writeSignIn(w, http.StatusOK, account, s)
}

func (h Handler) logout(w http.ResponseWriter, r *http.Request, account Account) {
	if err := h.accounts.RevokeSession(r.Context(), account.UserID, sessionDigest(r.Header.Get("x-session-hash"))); err != nil {
		internalError(w, "revoke session", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h Handler) me(w http.ResponseWriter, _ *http.Request, account Account) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		User      userBody `json:"user"`
		LearnerID string   `json:"learner_id"`
	}{newUserBody(account), account.LearnerID})
}

func (h Handler) updateMe(w http.ResponseWriter, r *http.Request, account Account) {
	input, ok := httpx.DecodeJSON[accountPatch](w, r)
	if !ok {
		return
	}
	if !input.FirstName.Set && !input.LastName.Set {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Provide at least one field.")
		return
	}
	change := AccountChange{LastName: input.LastName}
	if input.FirstName.Set {
		if input.FirstName.Value == nil {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "first_name cannot be null.")
			return
		}
		name, ok := validName(w, "first_name", *input.FirstName.Value)
		if !ok {
			return
		}
		change.FirstName = &name
	}
	if input.LastName.Value != nil {
		name, ok := validName(w, "last_name", *input.LastName.Value)
		if !ok {
			return
		}
		change.LastName.Value = &name
	}
	if err := h.accounts.UpdateAccount(r.Context(), account.UserID, change); err != nil {
		internalError(w, "update account", err)
		return
	}
	updated, err := h.accounts.Account(r.Context(), account.UserID, sessionDigest(r.Header.Get("x-session-hash")))
	if err != nil {
		internalError(w, "load account", err)
		return
	}
	h.me(w, r, updated)
}

func (h Handler) Require(next func(http.ResponseWriter, *http.Request, Account)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, hasBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		identifier := r.Header.Get("x-session-hash")
		userID, err := parseToken(h.secret, token, time.Now())
		if !hasBearer || identifier == "" || err != nil {
			unauthenticated(w)
			return
		}
		account, err := h.accounts.Account(r.Context(), userID, sessionDigest(identifier))
		if errors.Is(err, ErrNotFound) {
			unauthenticated(w)
			return
		}
		if err != nil {
			internalError(w, "load session", err)
			return
		}
		next(w, r, account)
	}
}

func validCredentials(w http.ResponseWriter, input credentials) (credentials, bool) {
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	address, err := mail.ParseAddress(input.Email)
	if err != nil || address.Address != input.Email || len(input.Email) > 254 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Email must be a valid address.")
		return credentials{}, false
	}
	if n := utf8.RuneCountInString(input.Password); n < 8 || n > 128 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Password must be 8 to 128 characters.")
		return credentials{}, false
	}
	return input, true
}

func validName(w http.ResponseWriter, field, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", field+" must be 1 to 100 characters.")
		return "", false
	}
	return name, true
}

func newSession() (session, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return session{}, err
	}
	identifier := hex.EncodeToString(raw)
	return session{identifier: identifier, digest: sessionDigest(identifier), expiresAt: time.Now().Add(sessionLifetime).Truncate(time.Second)}, nil
}

func sessionDigest(identifier string) []byte {
	digest := sha256.Sum256([]byte(identifier))
	return digest[:]
}

func (h Handler) writeSignIn(w http.ResponseWriter, status int, account Account, s session) {
	token, err := signToken(h.secret, account.UserID, s.expiresAt)
	if err != nil {
		internalError(w, "sign token", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(signInBody{AccessToken: token, SessionHash: s.identifier, ExpiresAt: s.expiresAt.UTC(), User: newUserBody(account)})
}

func unauthenticated(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Valid bearer token and x-session-hash are required.")
}

func internalError(w http.ResponseWriter, operation string, err error) {
	slog.Error(operation, "err", err)
	httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error.")
}
