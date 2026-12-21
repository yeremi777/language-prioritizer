//go:build integration

package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/config"
	"github.com/yeremi777/language-prioritizer/internal/database/dbtest"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

func TestAuthenticatedPlannerFlow(t *testing.T) {
	pool := dbtest.Migrated(t)
	if _, err := pool.Exec(context.Background(), "INSERT INTO languages (code,name) VALUES ('ja-JP','Japanese')"); err != nil {
		t.Fatal(err)
	}
	h := httpx.Handler(nil, nil, func(m httpx.Mux) {
		register(m, pool, config.Config{JWTSecret: []byte(strings.Repeat("k", 32)), MaxActiveLanguages: 5})
	})
	call := func(method, path, body, token, hash string, want int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("x-session-hash", hash)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	var session struct {
		AccessToken string `json:"access_token"`
		SessionHash string `json:"session_hash"`
	}
	if err := json.Unmarshal(call("POST", "/api/v1/auth/register", `{"email":"planner-flow@example.com","password":"correct horse","first_name":"Planner"}`, "", "", 201), &session); err != nil {
		t.Fatal(err)
	}
	token, hash := session.AccessToken, session.SessionHash
	call("PATCH", "/api/v1/profile", `{"time_zone":"UTC","weekly_budget_minutes":30}`, token, hash, 200)
	call("POST", "/api/v1/learner/languages", `{"language_code":"ja-JP","mode":"active","target_weekly_minutes":30}`, token, hash, 201)
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monday := today.AddDate(0, 0, -(int(today.Weekday())+6)%7)
	week := monday.Format(time.DateOnly)
	call("PUT", "/api/v1/availability/"+week, `{"time_zone":"UTC","windows":[]}`, token, hash, 200)
	var draft struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(call("POST", "/api/v1/plans", `{"week_start":"`+week+`"}`, token, hash, 201), &draft); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/v1/plans/"+draft.ID+"/publish", "", token, hash, 200)
	call("GET", "/api/v1/plans/current?week_start="+week, "", token, hash, 200)
	study := `{"request_id":"00000000-0000-0000-0000-000000000123","language_code":"ja-JP","study_date":"` + today.Format(time.DateOnly) + `","minutes":20}`
	call("POST", "/api/v1/study-sessions", study, token, hash, 201)
	call("POST", "/api/v1/study-sessions", study, token, hash, 200)
	call("GET", "/api/v1/progress?week_start="+week, "", token, hash, 200)
	var other struct {
		AccessToken string `json:"access_token"`
		SessionHash string `json:"session_hash"`
	}
	if err := json.Unmarshal(call("POST", "/api/v1/auth/register", `{"email":"other-flow@example.com","password":"correct horse","first_name":"Other"}`, "", "", 201), &other); err != nil {
		t.Fatal(err)
	}
	call("GET", "/api/v1/plans/"+draft.ID, "", other.AccessToken, other.SessionHash, 404)
}
