//go:build integration

package planner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/auth"
	"github.com/yeremi777/language-prioritizer/internal/database/dbtest"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

func TestDraftWithNoAvailability(t *testing.T) {
	pool := dbtest.Migrated(t)
	ctx := context.Background()
	var learnerID string
	err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (email,password_hash,first_name) VALUES ('plan@example.com','hash','Planner') RETURNING id) INSERT INTO learners (user_id,time_zone,time_zone_confirmed) SELECT id,'UTC',true FROM u RETURNING id`).Scan(&learnerID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO languages (code,name) VALUES ('ja-JP','Japanese')")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO learner_languages (learner_id,language_code,mode,priority_rank,target_weekly_minutes) VALUES ($1,'ja-JP','active',1,90)", learnerID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO weekly_availability (learner_id,week_start,time_zone,windows) VALUES ($1,'2026-12-21','UTC','[]')", learnerID)
	if err != nil {
		t.Fatal(err)
	}
	guard := func(next func(http.ResponseWriter, *http.Request, auth.User)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { next(w, r, auth.User{LearnerID: learnerID}) }
	}
	planner := NewHandler(pool, guard)
	planner.now = func() time.Time { return time.Date(2026, 12, 21, 5, 0, 0, 0, time.UTC) }
	h := httpx.Handler(nil, nil, planner.Register)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/plans", strings.NewReader(`{"week_start":"2026-12-21"}`)))
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"status":"draft"`) {
		t.Fatalf("draft: %d %s", w.Code, w.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("draft ID: %+v, %v", created, err)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/plans/"+created.ID, nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"draft"`) {
		t.Fatalf("saved draft: %d %s", w.Code, w.Body.String())
	}
	_, err = pool.Exec(ctx, `UPDATE weekly_availability SET windows='[{"start":"2026-12-21T22:00:00Z","end":"2026-12-21T23:00:00Z"}]' WHERE learner_id=$1`, learnerID)
	if err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/plans/"+created.ID+"/publish", nil))
	if w.Code != 409 || !strings.Contains(w.Body.String(), `PLAN_STALE`) {
		t.Fatalf("stale publish: %d %s", w.Code, w.Body.String())
	}
	_, err = pool.Exec(ctx, "UPDATE weekly_availability SET windows='[]' WHERE learner_id=$1", learnerID)
	if err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/plans/"+created.ID+"/publish", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"published"`) {
		t.Fatalf("publish: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/plans/current?week_start=2026-12-21", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), created.ID) {
		t.Fatalf("current: %d %s", w.Code, w.Body.String())
	}
	var otherID string
	err = pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (email,password_hash,first_name) VALUES ('other@example.com','hash','Other') RETURNING id) INSERT INTO learners (user_id,time_zone,time_zone_confirmed) SELECT id,'UTC',true FROM u RETURNING id`).Scan(&otherID)
	if err != nil {
		t.Fatal(err)
	}
	otherGuard := func(next func(http.ResponseWriter, *http.Request, auth.User)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { next(w, r, auth.User{LearnerID: otherID}) }
	}
	other := NewHandler(pool, otherGuard)
	other.now = planner.now
	otherHTTP := httpx.Handler(nil, nil, other.Register)
	w = httptest.NewRecorder()
	otherHTTP.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/plans/"+created.ID, nil))
	if w.Code != 404 {
		t.Fatalf("foreign plan read: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	otherHTTP.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/availability/2026-12-21", nil))
	if w.Code != 404 {
		t.Fatalf("foreign availability read: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/plans/"+created.ID+"/publish", nil))
	if w.Code != 200 {
		t.Fatalf("repeat publish: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/plans", strings.NewReader(`{"week_start":"2026-12-21"}`)))
	if w.Code != 409 {
		t.Fatalf("locked week draft: %d %s", w.Code, w.Body.String())
	}
	study := `{"request_id":"00000000-0000-0000-0000-000000000001","language_code":"ja-JP","study_date":"2026-12-21","minutes":20}`
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/study-sessions", strings.NewReader(study)))
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"minutes":20`) {
		t.Fatalf("study: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/study-sessions", strings.NewReader(study)))
	if w.Code != 200 {
		t.Fatalf("retry: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/progress?week_start=2026-12-21", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"actual_minutes":20`) {
		t.Fatalf("progress: %d %s", w.Code, w.Body.String())
	}
	_, err = pool.Exec(ctx, "INSERT INTO weekly_availability (learner_id,week_start,time_zone,windows) VALUES ($1,'2026-12-28','UTC','[]')", learnerID)
	if err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/plans", strings.NewReader(`{"week_start":"2026-12-28"}`)))
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"reason":"neglect.days_since_study"`) {
		t.Fatalf("history: %d %s", w.Code, w.Body.String())
	}
	var firstFuture planDocument
	if err = json.Unmarshal(w.Body.Bytes(), &firstFuture); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/plans", strings.NewReader(`{"week_start":"2026-12-28"}`)))
	if w.Code != 201 {
		t.Fatalf("second future draft: %d %s", w.Code, w.Body.String())
	}
	var secondFuture planDocument
	if err = json.Unmarshal(w.Body.Bytes(), &secondFuture); err != nil {
		t.Fatal(err)
	}
	ids := []string{firstFuture.ID, secondFuture.ID}
	statuses := make([]int, 2)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			writer := httptest.NewRecorder()
			h.ServeHTTP(writer, httptest.NewRequest("POST", "/api/v1/plans/"+ids[i]+"/publish", nil))
			statuses[i] = writer.Code
		}(i)
	}
	wg.Wait()
	if !((statuses[0] == 200 && statuses[1] == 409) || (statuses[0] == 409 && statuses[1] == 200)) {
		t.Fatalf("competing publications: %v", statuses)
	}
	var currentCount int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM plans WHERE learner_id=$1 AND week_start='2026-12-28' AND status='published'", learnerID).Scan(&currentCount); err != nil || currentCount != 1 {
		t.Fatalf("current plans = %d, %v", currentCount, err)
	}
}

func TestDraftStoresPlannedSession(t *testing.T) {
	pool := dbtest.Migrated(t)
	ctx := context.Background()
	var learnerID, pathID string
	err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (email,password_hash,first_name) VALUES ('session@example.com','hash','Planner') RETURNING id) INSERT INTO learners (user_id,time_zone,time_zone_confirmed,weekly_budget_minutes) SELECT id,'UTC',true,30 FROM u RETURNING id`).Scan(&learnerID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO languages (code,name) VALUES ('ja-JP','Japanese')")
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(ctx, "INSERT INTO learning_paths (learner_id,language_code,title) VALUES ($1,'ja-JP','Path') RETURNING id", learnerID).Scan(&pathID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO learning_nodes (path_id,node_type,title,position) VALUES ($1,'lesson','Lesson',1)", pathID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO learner_languages (learner_id,language_code,mode,priority_rank,target_weekly_minutes,learning_path_id) VALUES ($1,'ja-JP','active',1,30,$2)", learnerID, pathID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO weekly_availability (learner_id,week_start,time_zone,windows) VALUES ($1,'2026-12-21','UTC','[{"start":"2026-12-21T22:00:00Z","end":"2026-12-21T23:00:00Z"}]')`, learnerID)
	if err != nil {
		t.Fatal(err)
	}
	guard := func(next func(http.ResponseWriter, *http.Request, auth.User)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { next(w, r, auth.User{LearnerID: learnerID}) }
	}
	planner := NewHandler(pool, guard)
	planner.now = func() time.Time { return time.Date(2026, 12, 21, 5, 0, 0, 0, time.UTC) }
	h := httpx.Handler(nil, nil, planner.Register)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/plans", strings.NewReader(`{"week_start":"2026-12-21"}`)))
	if w.Code != 201 {
		t.Fatalf("draft: %d %s", w.Code, w.Body.String())
	}
	var stored int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM planned_sessions WHERE learner_id=$1", learnerID).Scan(&stored); err != nil || stored != 1 {
		t.Fatalf("sessions: %d %v", stored, err)
	}
	var draft planDocument
	if err = json.Unmarshal(w.Body.Bytes(), &draft); err != nil || len(draft.Schedule.PlannedSessions) != 1 || draft.Schedule.PlannedSessions[0].ID == "" {
		t.Fatalf("planned session: %+v %v", draft, err)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/plans/"+draft.ID+"/publish", nil))
	if w.Code != 200 {
		t.Fatalf("publish: %d %s", w.Code, w.Body.String())
	}
	study := `{"request_id":"00000000-0000-0000-0000-000000000002","language_code":"ja-JP","study_date":"2026-12-21","minutes":20,"planned_session_id":"` + draft.Schedule.PlannedSessions[0].ID + `"}`
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/study-sessions", strings.NewReader(study)))
	if w.Code != 201 {
		t.Fatalf("linked study: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/progress?week_start=2026-12-21", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"remaining_minutes":10`) {
		t.Fatalf("linked progress: %d %s", w.Code, w.Body.String())
	}
	_, err = pool.Exec(ctx, "INSERT INTO weekly_availability (learner_id,week_start,time_zone,windows) VALUES ($1,'2026-12-28','UTC','[]')", learnerID)
	if err != nil {
		t.Fatal(err)
	}
	planner.now = func() time.Time { return time.Date(2026, 12, 28, 5, 0, 0, 0, time.UTC) }
	h = httpx.Handler(nil, nil, planner.Register)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/plans", strings.NewReader(`{"week_start":"2026-12-28"}`)))
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"reason":"target_deficit.daily_targets"`) {
		t.Fatalf("next week deficit: %d %s", w.Code, w.Body.String())
	}
}
