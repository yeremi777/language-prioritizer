package planner

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yeremi777/language-prioritizer/internal/auth"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

type Window struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}
type Availability struct {
	WeekStart string   `json:"week_start"`
	TimeZone  string   `json:"time_zone"`
	Windows   []Window `json:"windows"`
}
type availabilityInput struct {
	TimeZone string   `json:"time_zone"`
	Windows  []Window `json:"windows"`
}
type Handler struct {
	pool    *pgxpool.Pool
	require auth.Guard
	now     func() time.Time
}

func NewHandler(pool *pgxpool.Pool, require auth.Guard) Handler {
	return Handler{pool: pool, require: require, now: time.Now}
}
func (h Handler) Register(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/availability/{week_start}", h.require(h.getAvailability))
	mux.HandleFunc("PUT /api/v1/availability/{week_start}", h.require(h.putAvailability))
	mux.HandleFunc("POST /api/v1/plans", h.require(h.createPlan))
	mux.HandleFunc("GET /api/v1/plans/{id}", h.require(h.getPlan))
	mux.HandleFunc("POST /api/v1/plans/{id}/publish", h.require(h.publishPlan))
	mux.HandleFunc("GET /api/v1/plans/current", h.require(h.currentPlan))
	mux.HandleFunc("POST /api/v1/study-sessions", h.require(h.createStudy))
	mux.HandleFunc("GET /api/v1/study-sessions", h.require(h.listStudy))
	mux.HandleFunc("GET /api/v1/progress", h.require(h.progress))
}
func weekDate(s string) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil || d.Weekday() != time.Monday {
		return time.Time{}, errors.New("week_start must be a Monday date")
	}
	return d, nil
}
func (h Handler) getAvailability(w http.ResponseWriter, r *http.Request, u auth.User) {
	week := r.PathValue("week_start")
	if _, err := weekDate(week); err != nil {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("week_start", err.Error())))
		return
	}
	var a Availability
	var raw []byte
	err := h.pool.QueryRow(r.Context(), "SELECT time_zone, windows FROM weekly_availability WHERE learner_id=$1 AND week_start=$2", u.LearnerID, week).Scan(&a.TimeZone, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, 404, "NOT_FOUND", "Availability was not found.")
		return
	}
	if err != nil {
		plannerError(w, err)
		return
	}
	a.WeekStart = week
	if err = json.Unmarshal(raw, &a.Windows); err != nil {
		plannerError(w, err)
		return
	}
	writeJSON(w, 200, a)
}
func (h Handler) putAvailability(w http.ResponseWriter, r *http.Request, u auth.User) {
	week := r.PathValue("week_start")
	d, err := weekDate(week)
	if err != nil {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("week_start", err.Error())))
		return
	}
	input, ok := httpx.DecodeJSON[availabilityInput](w, r)
	if !ok {
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		plannerError(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), "SELECT 1 FROM learners WHERE id=$1 FOR UPDATE", u.LearnerID); err != nil {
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
	if !confirmed || input.TimeZone != zone {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("time_zone", "Set and confirm the profile time zone.")))
		return
	}
	if input.Windows == nil || len(input.Windows) > 100 {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("windows", "Provide a list of at most 100 windows.")))
		return
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		plannerError(w, err)
		return
	}
	start := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 7)
	windows := slices.Clone(input.Windows)
	slices.SortFunc(windows, func(a, b Window) int { return a.Start.Compare(b.Start) })
	for i, v := range windows {
		_, so := v.Start.Zone()
		_, eo := v.End.Zone()
		_, wantS := v.Start.In(loc).Zone()
		_, wantE := v.End.In(loc).Zone()
		if v.Start.IsZero() || v.End.IsZero() || so != wantS || eo != wantE || v.Start.Before(start) || v.End.After(end) || !v.End.After(v.Start) || (i > 0 && v.Start.Before(windows[i-1].End)) {
			httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("windows", "Windows must be valid, within the week, and must not overlap.")))
			return
		}
	}
	raw, err := json.Marshal(windows)
	if err != nil {
		plannerError(w, err)
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO weekly_availability (learner_id,week_start,time_zone,windows) VALUES ($1,$2,$3,$4) ON CONFLICT (learner_id,week_start) DO UPDATE SET time_zone=EXCLUDED.time_zone,windows=EXCLUDED.windows,updated_at=now()`, u.LearnerID, week, zone, raw)
	if err != nil {
		plannerError(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		plannerError(w, err)
		return
	}
	writeJSON(w, 200, Availability{week, zone, windows})
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func plannerError(w http.ResponseWriter, err error) {
	slog.Error("planner request", "err", err)
	httpx.WriteError(w, 500, "INTERNAL_ERROR", "Internal server error.")
}
