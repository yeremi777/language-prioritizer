package planner

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/yeremi777/language-prioritizer/internal/auth"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

type studyInput struct {
	RequestID        string  `json:"request_id"`
	LanguageCode     string  `json:"language_code"`
	StudyDate        string  `json:"study_date"`
	Minutes          int     `json:"minutes"`
	PlannedSessionID *string `json:"planned_session_id"`
}
type studyRecord struct {
	ID string `json:"id"`
	studyInput
	TimeZone string `json:"time_zone"`
}

func (h Handler) createStudy(w http.ResponseWriter, r *http.Request, u auth.User) {
	input, ok := httpx.DecodeJSON[studyInput](w, r)
	if !ok {
		return
	}
	if !httpx.IsUUID(input.RequestID) {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("request_id", "A UUID is required.")))
		return
	}
	if input.Minutes < 1 || input.Minutes > 1440 {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("minutes", "Use 1 to 1440 minutes.")))
		return
	}
	if input.PlannedSessionID != nil && !httpx.IsUUID(*input.PlannedSessionID) {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("planned_session_id", "A UUID is required.")))
		return
	}
	date, err := time.Parse(time.DateOnly, input.StudyDate)
	if err != nil {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("study_date", "Use YYYY-MM-DD.")))
		return
	}
	payload, err := json.Marshal(input)
	if err != nil {
		plannerError(w, err)
		return
	}
	hash := sha256.Sum256(payload)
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
	var existing studyRecord
	var oldHash []byte
	err = tx.QueryRow(r.Context(), "SELECT id,request_hash,language_code,study_date::text,minutes,planned_session_id,time_zone FROM actual_study_sessions WHERE learner_id=$1 AND request_id=$2", u.LearnerID, input.RequestID).Scan(&existing.ID, &oldHash, &existing.LanguageCode, &existing.StudyDate, &existing.Minutes, &existing.PlannedSessionID, &existing.TimeZone)
	if err == nil {
		if !bytes.Equal(oldHash, hash[:]) {
			httpx.WriteError(w, 409, "REQUEST_ID_REUSED", "Request ID was used for different study.")
			return
		}
		existing.RequestID = input.RequestID
		writeJSON(w, 200, existing)
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		plannerError(w, err)
		return
	}
	var zone string
	var confirmed bool
	err = tx.QueryRow(r.Context(), "SELECT time_zone,time_zone_confirmed FROM learners WHERE id=$1", u.LearnerID).Scan(&zone, &confirmed)
	if err != nil {
		plannerError(w, err)
		return
	}
	if !confirmed {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("time_zone", "Confirm the profile time zone.")))
		return
	}
	var participation bool
	err = tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT 1 FROM learner_languages WHERE learner_id=$1 AND language_code=$2)", u.LearnerID, input.LanguageCode).Scan(&participation)
	if err != nil {
		plannerError(w, err)
		return
	}
	if !participation {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("language_code", "Add this language first.")))
		return
	}
	if input.PlannedSessionID != nil {
		err = tx.QueryRow(r.Context(), `SELECT p.result->>'time_zone' FROM planned_sessions s JOIN plans p ON p.id=s.plan_id WHERE s.id=$1 AND s.learner_id=$2 AND s.language_code=$3 AND p.status IN ('published','superseded')`, *input.PlannedSessionID, u.LearnerID, input.LanguageCode).Scan(&zone)
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("planned_session_id", "Use a published session of this learner and language.")))
			return
		}
		if err != nil {
			plannerError(w, err)
			return
		}
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		plannerError(w, err)
		return
	}
	today := h.now().In(loc)
	todayDate := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if date.After(todayDate) {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("study_date", "Future study cannot be recorded.")))
		return
	}
	var id string
	err = tx.QueryRow(r.Context(), `INSERT INTO actual_study_sessions (learner_id,request_id,request_hash,language_code,planned_session_id,study_date,time_zone,minutes) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, u.LearnerID, input.RequestID, hash[:], input.LanguageCode, input.PlannedSessionID, input.StudyDate, zone, input.Minutes).Scan(&id)
	if err != nil {
		plannerError(w, err)
		return
	}
	_, err = tx.Exec(r.Context(), "UPDATE learners SET study_tracking_started_on=COALESCE(study_tracking_started_on,$2) WHERE id=$1", u.LearnerID, todayDate)
	if err != nil {
		plannerError(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		plannerError(w, err)
		return
	}
	writeJSON(w, 201, studyRecord{id, input, zone})
}
func (h Handler) listStudy(w http.ResponseWriter, r *http.Request, u auth.User) {
	week := r.URL.Query().Get("week_start")
	d, err := weekDate(week)
	if err != nil {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("week_start", err.Error())))
		return
	}
	rows, err := h.pool.Query(r.Context(), "SELECT id,request_id,language_code,study_date::text,minutes,planned_session_id,time_zone FROM actual_study_sessions WHERE learner_id=$1 AND study_date >= $2 AND study_date < $3 ORDER BY study_date,id", u.LearnerID, week, d.AddDate(0, 0, 7).Format(time.DateOnly))
	if err != nil {
		plannerError(w, err)
		return
	}
	defer rows.Close()
	result := []studyRecord{}
	for rows.Next() {
		var x studyRecord
		if err = rows.Scan(&x.ID, &x.RequestID, &x.LanguageCode, &x.StudyDate, &x.Minutes, &x.PlannedSessionID, &x.TimeZone); err != nil {
			plannerError(w, err)
			return
		}
		result = append(result, x)
	}
	if err = rows.Err(); err != nil {
		plannerError(w, err)
		return
	}
	writeJSON(w, 200, result)
}

type progressRow struct {
	LanguageCode     string `json:"language_code"`
	Date             string `json:"date"`
	TargetMinutes    *int   `json:"target_minutes"`
	ActualMinutes    int    `json:"actual_minutes"`
	RemainingMinutes int    `json:"remaining_minutes"`
	BonusMinutes     int    `json:"bonus_minutes"`
	Met              *bool  `json:"met"`
}
type progressResult struct {
	WeekStart string        `json:"week_start"`
	PlanID    *string       `json:"plan_id"`
	Days      []progressRow `json:"days"`
}

func (h Handler) progress(w http.ResponseWriter, r *http.Request, u auth.User) {
	week := r.URL.Query().Get("week_start")
	d, err := weekDate(week)
	if err != nil {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("week_start", err.Error())))
		return
	}
	result := progressResult{WeekStart: week, Days: []progressRow{}}
	var id string
	err = h.pool.QueryRow(r.Context(), "SELECT id FROM plans WHERE learner_id=$1 AND week_start=$2 AND status='published'", u.LearnerID, week).Scan(&id)
	if err == nil {
		result.PlanID = &id
		doc, e := readPlan(r.Context(), h.pool, id, u.LearnerID)
		if e != nil {
			plannerError(w, e)
			return
		}
		for _, target := range doc.Schedule.DailyTargets {
			minutes := target.Minutes
			result.Days = append(result.Days, progressRow{LanguageCode: target.LanguageCode, Date: target.Date.String(), TargetMinutes: &minutes})
		}
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		plannerError(w, err)
		return
	}
	rows, err := h.pool.Query(r.Context(), "SELECT language_code,study_date::text,SUM(minutes)::int FROM actual_study_sessions WHERE learner_id=$1 AND study_date >= $2 AND study_date < $3 GROUP BY language_code,study_date", u.LearnerID, week, d.AddDate(0, 0, 7).Format(time.DateOnly))
	if err != nil {
		plannerError(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var code, date string
		var minutes int
		if err = rows.Scan(&code, &date, &minutes); err != nil {
			plannerError(w, err)
			return
		}
		found := false
		for i := range result.Days {
			if result.Days[i].LanguageCode == code && result.Days[i].Date == date {
				result.Days[i].ActualMinutes = minutes
				found = true
				break
			}
		}
		if !found {
			result.Days = append(result.Days, progressRow{LanguageCode: code, Date: date, ActualMinutes: minutes})
		}
	}
	if err = rows.Err(); err != nil {
		plannerError(w, err)
		return
	}
	for i := range result.Days {
		x := &result.Days[i]
		if x.TargetMinutes != nil {
			x.RemainingMinutes = max(0, *x.TargetMinutes-x.ActualMinutes)
			x.BonusMinutes = max(0, x.ActualMinutes-*x.TargetMinutes)
			met := x.ActualMinutes >= *x.TargetMinutes
			x.Met = &met
		}
	}
	slices.SortFunc(result.Days, func(a, b progressRow) int {
		if a.LanguageCode < b.LanguageCode {
			return -1
		}
		if a.LanguageCode > b.LanguageCode {
			return 1
		}
		if a.Date < b.Date {
			return -1
		}
		if a.Date > b.Date {
			return 1
		}
		return 0
	})
	writeJSON(w, 200, result)
}
