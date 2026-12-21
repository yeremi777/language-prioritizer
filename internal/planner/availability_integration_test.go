//go:build integration

package planner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeremi777/language-prioritizer/internal/auth"
	"github.com/yeremi777/language-prioritizer/internal/database/dbtest"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

func TestAvailabilityRoundTrip(t *testing.T) {
	pool := dbtest.Migrated(t)
	ctx := context.Background()
	var learnerID string
	err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (email,password_hash,first_name) VALUES ('planner@example.com','hash','Planner') RETURNING id) INSERT INTO learners (user_id,time_zone,time_zone_confirmed) SELECT id,'Asia/Jakarta',true FROM u RETURNING id`).Scan(&learnerID)
	if err != nil {
		t.Fatal(err)
	}
	guard := func(next func(http.ResponseWriter, *http.Request, auth.User)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { next(w, r, auth.User{LearnerID: learnerID}) }
	}
	h := httpx.Handler(nil, nil, NewHandler(pool, guard).Register)
	req := httptest.NewRequest("PUT", "/api/v1/availability/2026-12-21", strings.NewReader(`{"time_zone":"Asia/Jakarta","windows":[{"start":"2026-12-21T19:00:00+07:00","end":"2026-12-21T20:00:00+07:00"}]}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/availability/2026-12-21", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "2026-12-21T19:00:00+07:00") {
		t.Fatalf("get: %d %s", w.Code, w.Body.String())
	}
}
