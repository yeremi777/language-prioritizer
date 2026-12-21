package learner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeremi777/language-prioritizer/internal/auth"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
	"github.com/yeremi777/language-prioritizer/internal/language"
)

type call struct {
	learnerID, code string
	maxActive       int
}

type fakeStore struct {
	err   error
	calls []call
}

func (f *fakeStore) record(c call) error { f.calls = append(f.calls, c); return f.err }

func (f *fakeStore) Profile(_ context.Context, learnerID string) (Profile, error) {
	return defaultProfile, f.record(call{learnerID: learnerID})
}

func (f *fakeStore) UpdateProfile(_ context.Context, learnerID string, change ProfileChange) (Profile, error) {
	p, err := change.apply(defaultProfile)
	if err != nil {
		return Profile{}, err
	}
	return p, f.record(call{learnerID: learnerID})
}

func (f *fakeStore) Participations(_ context.Context, learnerID string) ([]Participation, error) {
	return []Participation{}, f.record(call{learnerID: learnerID})
}

func (f *fakeStore) AddParticipation(_ context.Context, learnerID string, input NewParticipation, maxActive int) (Participation, error) {
	p, err := input.participation(0)
	if err != nil {
		return Participation{}, err
	}
	p.Language = language.Language{Code: input.LanguageCode, Name: "Japanese"}
	return p, f.record(call{learnerID: learnerID, code: input.LanguageCode, maxActive: maxActive})
}

func (f *fakeStore) UpdateParticipation(_ context.Context, learnerID, code string, change ParticipationChange, maxActive int) (Participation, error) {
	p, err := change.apply(Participation{Language: language.Language{Code: code, Name: "Japanese"}, Mode: Paused}, 0)
	if err != nil {
		return Participation{}, err
	}
	return p, f.record(call{learnerID: learnerID, code: code, maxActive: maxActive})
}

func requireStub(next func(http.ResponseWriter, *http.Request, auth.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-test-learner") == "" {
			httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Valid bearer token and x-session-hash are required.")
			return
		}
		next(w, r, auth.User{LearnerID: r.Header.Get("x-test-learner")})
	}
}

func TestLearnerRoutes(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body string
		storeErr                 error
		status                   int
		want                     string
		call                     *call
	}{
		{"profile", "GET", "/api/v1/profile", "", nil, 200, `{"time_zone":"UTC","time_zone_confirmed":false,"weekly_budget_minutes":270,"allocation_unit_minutes":15,"preferred_session_minutes":45,"minimum_session_minutes":10}`, &call{learnerID: "l1"}},
		{"update profile", "PATCH", "/api/v1/profile", `{"time_zone":"Asia/Jakarta"}`, nil, 200, `{"time_zone":"Asia/Jakarta","time_zone_confirmed":true,"weekly_budget_minutes":270,"allocation_unit_minutes":15,"preferred_session_minutes":45,"minimum_session_minutes":10}`, &call{learnerID: "l1"}},
		{"invalid profile", "PATCH", "/api/v1/profile", `{"time_zone":"Mars/Olympus","allocation_unit_minutes":0}`, nil, 422, `{"error":{"code":"VALIDATION_FAILED","details":{"fields":[{"field":"time_zone","message":"Must be an IANA time zone name."},{"field":"allocation_unit_minutes","message":"Must be an integer from 1 to 1440."}]},"message":"Request has invalid fields."}}`, nil},
		{"malformed profile", "PATCH", "/api/v1/profile", `{"budget":1}`, nil, 400, `"MALFORMED_JSON"`, nil},
		{"list", "GET", "/api/v1/learner/languages", "", nil, 200, `[]`, &call{learnerID: "l1"}},
		{"add", "POST", "/api/v1/learner/languages", `{"language_code":"ja-JP","mode":"active","target_weekly_minutes":90}`, nil, 201, `{"language":{"code":"ja-JP","name":"Japanese","variant":""},"mode":"active","priority_rank":1,"min_weekly_minutes":0,"target_weekly_minutes":90,"max_weekly_minutes":null,"proficiency_framework":null,"proficiency_version":null,"proficiency_level":null,"learning_path_id":null}`, &call{learnerID: "l1", code: "ja-JP", maxActive: 5}},
		{"add over cap", "POST", "/api/v1/learner/languages", `{"language_code":"ja-JP","mode":"active"}`, LimitError{ActiveCount: 5, MaximumAllowed: 5}, 409, `{"error":{"code":"ACTIVE_LANGUAGE_LIMIT_REACHED","details":{"active_count":5,"maximum_allowed":5},"message":"The maximum number of active learning languages has been reached."}}`, nil},
		{"add duplicate", "POST", "/api/v1/learner/languages", `{"language_code":"ja-JP","mode":"paused"}`, ErrAlreadyAdded, 409, `"LANGUAGE_ALREADY_ADDED"`, nil},
		{"add invalid", "POST", "/api/v1/learner/languages", `{"language_code":"ja-JP","mode":"fluent"}`, nil, 422, `"field":"mode"`, nil},
		{"update", "PATCH", "/api/v1/learner/languages/ja-JP", `{"mode":"active"}`, nil, 200, `"priority_rank":1`, &call{learnerID: "l1", code: "ja-JP", maxActive: 5}},
		{"update missing", "PATCH", "/api/v1/learner/languages/fr-FR", `{"mode":"paused"}`, ErrNotFound, 404, `"NOT_FOUND"`, nil},
		{"update over cap", "PATCH", "/api/v1/learner/languages/ja-JP", `{"mode":"active"}`, LimitError{ActiveCount: 5, MaximumAllowed: 5}, 409, `"ACTIVE_LANGUAGE_LIMIT_REACHED"`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{err: tc.storeErr}
			h := httpx.Handler(nil, nil, NewHandler(store, requireStub, 5).Register)
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			r.Header.Set("x-test-learner", "l1")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			body := strings.TrimSpace(w.Body.String())
			if w.Code != tc.status || (strings.HasPrefix(tc.want, "{") || strings.HasPrefix(tc.want, "[")) && body != tc.want || !strings.Contains(body, tc.want) {
				t.Fatalf("status=%d body=%s", w.Code, body)
			}
			if tc.call != nil && (len(store.calls) != 1 || store.calls[0] != *tc.call) {
				t.Fatalf("calls = %+v", store.calls)
			}
		})
	}
}

func TestLearnerRoutesRequireAuthentication(t *testing.T) {
	store := &fakeStore{}
	h := httpx.Handler(nil, nil, NewHandler(store, requireStub, 5).Register)
	for _, route := range [][2]string{{"GET", "/api/v1/profile"}, {"PATCH", "/api/v1/profile"}, {"GET", "/api/v1/learner/languages"}, {"POST", "/api/v1/learner/languages"}, {"PATCH", "/api/v1/learner/languages/ja-JP"}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(route[0], route[1], strings.NewReader(`{}`)))
		if w.Code != 401 {
			t.Errorf("%s %s status=%d", route[0], route[1], w.Code)
		}
	}
	if len(store.calls) != 0 {
		t.Fatalf("store reached without authentication: %+v", store.calls)
	}
}
