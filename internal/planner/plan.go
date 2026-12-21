package planner

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/yeremi777/language-prioritizer/internal/allocation"
	"github.com/yeremi777/language-prioritizer/internal/auth"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
	"github.com/yeremi777/language-prioritizer/internal/learningpath"
	"github.com/yeremi777/language-prioritizer/internal/schedule"
	"github.com/yeremi777/language-prioritizer/internal/scoring"
)

type planInput struct {
	WeekStart string `json:"week_start"`
}
type planDocument struct {
	ID         string            `json:"id"`
	WeekStart  string            `json:"week_start"`
	Status     string            `json:"status"`
	TimeZone   string            `json:"time_zone"`
	Scores     []scoring.Result  `json:"scores"`
	Allocation allocation.Result `json:"allocation"`
	Schedule   schedule.Result   `json:"schedule"`
}
type planSnapshot struct {
	SourceFingerprint string                         `json:"source_fingerprint"`
	ProfileZone       string                         `json:"profile_zone"`
	ProfileBudget     int                            `json:"profile_budget"`
	ProfileUnit       int                            `json:"profile_unit"`
	MinimumSession    int                            `json:"minimum_session"`
	PreferredSession  int                            `json:"preferred_session"`
	Participations    []allocation.Participation     `json:"participations"`
	Selected          map[string]string              `json:"selected"`
	Eligible          map[string][]schedule.Activity `json:"eligible"`
	Availability      []Window                       `json:"availability"`
}

func (h Handler) createPlan(w http.ResponseWriter, r *http.Request, u auth.User) {
	input, ok := httpx.DecodeJSON[planInput](w, r)
	if !ok {
		return
	}
	week, err := weekDate(input.WeekStart)
	if err != nil {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("week_start", err.Error())))
		return
	}
	now := h.now().UTC()
	tx, err := h.pool.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		plannerError(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var snap planSnapshot
	var confirmed bool
	err = tx.QueryRow(r.Context(), "SELECT time_zone,time_zone_confirmed,weekly_budget_minutes,allocation_unit_minutes,minimum_session_minutes,preferred_session_minutes FROM learners WHERE id=$1", u.LearnerID).Scan(&snap.ProfileZone, &confirmed, &snap.ProfileBudget, &snap.ProfileUnit, &snap.MinimumSession, &snap.PreferredSession)
	if err != nil {
		plannerError(w, err)
		return
	}
	if !confirmed {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("time_zone", "Confirm the profile time zone.")))
		return
	}
	loc, err := time.LoadLocation(snap.ProfileZone)
	if err != nil {
		plannerError(w, err)
		return
	}
	today := now.In(loc)
	current := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	current = current.AddDate(0, 0, -int(current.Weekday()+6)%7)
	if week.Before(current) {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("week_start", "Choose the current or a future week.")))
		return
	}
	weekLocalStart := time.Date(week.Year(), week.Month(), week.Day(), 0, 0, 0, 0, loc)
	if !now.Before(weekLocalStart) {
		var alreadyPublished bool
		if err = tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT 1 FROM plans WHERE learner_id=$1 AND week_start=$2 AND status='published')", u.LearnerID, input.WeekStart).Scan(&alreadyPublished); err != nil {
			plannerError(w, err)
			return
		}
		if alreadyPublished {
			httpx.WriteError(w, 409, "PLAN_LOCKED", "The current week already has an accepted plan.")
			return
		}
	}
	var savedZone string
	var rawWindows []byte
	err = tx.QueryRow(r.Context(), "SELECT time_zone,windows FROM weekly_availability WHERE learner_id=$1 AND week_start=$2", u.LearnerID, input.WeekStart).Scan(&savedZone, &rawWindows)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("availability", "Save availability for this week.")))
		return
	}
	if err != nil {
		plannerError(w, err)
		return
	}
	if savedZone != snap.ProfileZone {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("availability", "Save availability for the current time zone.")))
		return
	}
	if err = json.Unmarshal(rawWindows, &snap.Availability); err != nil {
		plannerError(w, err)
		return
	}
	rows, err := tx.Query(r.Context(), `SELECT language_code,priority_rank,min_weekly_minutes,target_weekly_minutes,max_weekly_minutes,learning_path_id FROM learner_languages WHERE learner_id=$1 AND mode='active' ORDER BY priority_rank`, u.LearnerID)
	if err != nil {
		plannerError(w, err)
		return
	}
	snap.Selected = map[string]string{}
	snap.Eligible = map[string][]schedule.Activity{}
	var scoreInputs []scoring.Participation
	for rows.Next() {
		var p allocation.Participation
		var path *string
		if err = rows.Scan(&p.LanguageCode, &p.Rank, &p.MinMinutes, &p.TargetMinutes, &p.MaxMinutes, &path); err != nil {
			break
		}
		p.Active = true
		snap.Participations = append(snap.Participations, p)
		scoreInputs = append(scoreInputs, scoring.Participation{LanguageCode: p.LanguageCode, Rank: p.Rank})
		if path != nil {
			snap.Selected[p.LanguageCode] = *path
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		plannerError(w, err)
		return
	}
	if len(scoreInputs) == 0 {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("languages", "Add an active language.")))
		return
	}
	for _, p := range snap.Participations {
		nodes, e := learningpath.EligibleActivitiesTx(r.Context(), tx, u.LearnerID, p.LanguageCode)
		if e != nil {
			plannerError(w, e)
			return
		}
		acts := []schedule.Activity{}
		for _, n := range nodes {
			acts = append(acts, schedule.Activity{ID: n.ID, PathID: n.PathID, Optional: n.Optional, Completed: n.CompletedAt != nil})
		}
		snap.Eligible[p.LanguageCode] = acts
	}
	date := scoring.NewDate(week.Year(), week.Month(), week.Day())
	planningDate := scoring.NewDate(today.Year(), today.Month(), today.Day())
	codes := make([]string, len(scoreInputs))
	for i, p := range scoreInputs {
		codes[i] = p.LanguageCode
	}
	history, err := loadHistory(r.Context(), tx, u.LearnerID, date, planningDate, codes)
	if err != nil {
		plannerError(w, err)
		return
	}
	scores, err := scoring.Score(scoring.Input{Participations: scoreInputs, PlanningDate: planningDate, WeekStart: date, Location: loc, Snapshot: history, Policy: scoring.DefaultPolicy()})
	if err != nil {
		plannerError(w, err)
		return
	}
	allocated, err := allocation.Allocate(allocation.Input{LearnerID: u.LearnerID, WeekStart: date, BudgetMinutes: snap.ProfileBudget, UnitMinutes: snap.ProfileUnit, Participations: snap.Participations, Scores: scores, Policy: allocation.DefaultPolicy()})
	if err != nil {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("allocation", err.Error())))
		return
	}
	windows := make([]schedule.Window, len(snap.Availability))
	for i, v := range snap.Availability {
		windows[i] = schedule.Window{Start: v.Start, End: v.End}
	}
	scheduled, err := schedule.Plan(schedule.Input{LearnerID: u.LearnerID, WeekStart: date, TimeZone: snap.ProfileZone, TimeZoneRulesVersion: "system", EvaluatedAt: now, Allocation: allocated, SelectedPaths: snap.Selected, Eligible: snap.Eligible, Availability: windows, Preferences: schedule.Preferences{MinSessionMinutes: snap.MinimumSession, PreferredSessionMinutes: snap.PreferredSession}, Policy: schedule.DefaultPolicy()})
	if err != nil {
		plannerError(w, err)
		return
	}
	doc := planDocument{WeekStart: input.WeekStart, Status: "draft", TimeZone: snap.ProfileZone, Scores: scores, Allocation: allocated, Schedule: scheduled}
	snap.SourceFingerprint, err = sourceFingerprint(r.Context(), tx, u.LearnerID, input.WeekStart)
	if err != nil {
		plannerError(w, err)
		return
	}
	snapshotJSON, err := json.Marshal(snap)
	if err != nil {
		plannerError(w, err)
		return
	}
	resultJSON, err := json.Marshal(doc)
	if err != nil {
		plannerError(w, err)
		return
	}
	err = tx.QueryRow(r.Context(), "INSERT INTO plans (learner_id,week_start,status,snapshot,result) VALUES ($1,$2,'draft',$3,$4) RETURNING id", u.LearnerID, input.WeekStart, snapshotJSON, resultJSON).Scan(&doc.ID)
	if err != nil {
		plannerError(w, err)
		return
	}
	for i := range doc.Schedule.PlannedSessions {
		s := &doc.Schedule.PlannedSessions[i]
		err = tx.QueryRow(r.Context(), `INSERT INTO planned_sessions (plan_id,learner_id,language_code,activity_id,starts_at,ends_at,study_date) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, doc.ID, u.LearnerID, s.LanguageCode, s.ActivityID, s.Start, s.End, s.Date.String()).Scan(&s.ID)
		if err != nil {
			plannerError(w, err)
			return
		}
	}
	resultJSON, err = json.Marshal(doc)
	if err != nil {
		plannerError(w, err)
		return
	}
	if _, err = tx.Exec(r.Context(), "UPDATE plans SET result=$2 WHERE id=$1", doc.ID, resultJSON); err != nil {
		plannerError(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		plannerError(w, err)
		return
	}
	writeJSON(w, 201, doc)
}
func (h Handler) getPlan(w http.ResponseWriter, r *http.Request, u auth.User) {
	if !httpx.IsUUID(r.PathValue("id")) {
		httpx.WriteError(w, 404, "NOT_FOUND", "Plan was not found.")
		return
	}
	doc, err := readPlan(r.Context(), h.pool, r.PathValue("id"), u.LearnerID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, 404, "NOT_FOUND", "Plan was not found.")
		return
	}
	if err != nil {
		plannerError(w, err)
		return
	}
	writeJSON(w, 200, doc)
}

func (h Handler) currentPlan(w http.ResponseWriter, r *http.Request, u auth.User) {
	week := r.URL.Query().Get("week_start")
	if week == "" {
		var zone string
		if err := h.pool.QueryRow(r.Context(), "SELECT time_zone FROM learners WHERE id=$1", u.LearnerID).Scan(&zone); err != nil {
			plannerError(w, err)
			return
		}
		loc, err := time.LoadLocation(zone)
		if err != nil {
			plannerError(w, err)
			return
		}
		today := h.now().In(loc)
		day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
		week = day.AddDate(0, 0, -(int(day.Weekday())+6)%7).Format(time.DateOnly)
	}
	if _, err := weekDate(week); err != nil {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("week_start", err.Error())))
		return
	}
	var id string
	err := h.pool.QueryRow(r.Context(), "SELECT id FROM plans WHERE learner_id=$1 AND week_start=$2 AND status='published'", u.LearnerID, week).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, 404, "NOT_FOUND", "Plan was not found.")
		return
	}
	if err != nil {
		plannerError(w, err)
		return
	}
	doc, err := readPlan(r.Context(), h.pool, id, u.LearnerID)
	if err != nil {
		plannerError(w, err)
		return
	}
	writeJSON(w, 200, doc)
}
func (h Handler) publishPlan(w http.ResponseWriter, r *http.Request, u auth.User) {
	id := r.PathValue("id")
	if !httpx.IsUUID(id) {
		httpx.WriteError(w, 404, "NOT_FOUND", "Plan was not found.")
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		plannerError(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), "SELECT 1 FROM learners WHERE id=$1 FOR UPDATE", u.LearnerID)
	if err != nil {
		plannerError(w, err)
		return
	}
	var status, week string
	var raw []byte
	var rawSnapshot []byte
	err = tx.QueryRow(r.Context(), "SELECT status,week_start::text,result,snapshot FROM plans WHERE id=$1 AND learner_id=$2 FOR UPDATE", id, u.LearnerID).Scan(&status, &week, &raw, &rawSnapshot)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, 404, "NOT_FOUND", "Plan was not found.")
		return
	}
	if err != nil {
		plannerError(w, err)
		return
	}
	var doc planDocument
	if err = json.Unmarshal(raw, &doc); err != nil {
		plannerError(w, err)
		return
	}
	doc.ID = id
	doc.Status = status
	if status == "published" {
		writeJSON(w, 200, doc)
		return
	}
	if status != "draft" {
		httpx.WriteError(w, 409, "PLAN_STALE", "The plan cannot be published.")
		return
	}
	var snap planSnapshot
	if err = json.Unmarshal(rawSnapshot, &snap); err != nil {
		plannerError(w, err)
		return
	}
	currentFingerprint, err := sourceFingerprint(r.Context(), tx, u.LearnerID, week)
	if err != nil {
		plannerError(w, err)
		return
	}
	if currentFingerprint != snap.SourceFingerprint {
		httpx.WriteError(w, 409, "PLAN_STALE", "Planning inputs changed. Create a new draft.")
		return
	}
	now := h.now()
	loc, err := time.LoadLocation(doc.TimeZone)
	if err != nil {
		plannerError(w, err)
		return
	}
	weekDay, err := weekDate(week)
	if err != nil {
		plannerError(w, err)
		return
	}
	weekStart := time.Date(weekDay.Year(), weekDay.Month(), weekDay.Day(), 0, 0, 0, 0, loc)
	if now.After(weekStart.AddDate(0, 0, 7)) {
		httpx.WriteError(w, 409, "PLAN_LOCKED", "The week has ended.")
		return
	}
	for _, s := range doc.Schedule.PlannedSessions {
		if !s.Start.After(now) {
			httpx.WriteError(w, 409, "PLAN_STALE", "A planned session has started.")
			return
		}
	}
	var previousID *string
	var previousZone *string
	err = tx.QueryRow(r.Context(), "SELECT id,result->>'time_zone' FROM plans WHERE learner_id=$1 AND week_start=$2 AND status='published' FOR UPDATE", u.LearnerID, week).Scan(&previousID, &previousZone)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		plannerError(w, err)
		return
	}
	if previousID != nil {
		prevLoc, e := time.LoadLocation(*previousZone)
		if e != nil {
			plannerError(w, e)
			return
		}
		prevStart := time.Date(weekDay.Year(), weekDay.Month(), weekDay.Day(), 0, 0, 0, 0, prevLoc)
		if !now.Before(prevStart) {
			httpx.WriteError(w, 409, "PLAN_LOCKED", "The current plan cannot be replaced after its week starts.")
			return
		}
		_, err = tx.Exec(r.Context(), "UPDATE plans SET status='superseded' WHERE id=$1", *previousID)
		if err != nil {
			plannerError(w, err)
			return
		}
	}
	_, err = tx.Exec(r.Context(), "UPDATE plans SET status='published',published_at=$2 WHERE id=$1", id, now)
	if err != nil {
		plannerError(w, err)
		return
	}
	localNow := now.In(loc)
	trackingDate := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, time.UTC)
	if _, err = tx.Exec(r.Context(), "UPDATE learners SET study_tracking_started_on=COALESCE(study_tracking_started_on,$2) WHERE id=$1", u.LearnerID, trackingDate); err != nil {
		plannerError(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		plannerError(w, err)
		return
	}
	doc.Status = "published"
	writeJSON(w, 200, doc)
}
func readPlan(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id, learnerID string) (planDocument, error) {
	var doc planDocument
	var raw []byte
	var status string
	err := q.QueryRow(ctx, "SELECT status,result FROM plans WHERE id=$1 AND learner_id=$2", id, learnerID).Scan(&status, &raw)
	if err != nil {
		return doc, err
	}
	if err = json.Unmarshal(raw, &doc); err != nil {
		return doc, err
	}
	doc.ID = id
	doc.Status = status
	return doc, nil
}
