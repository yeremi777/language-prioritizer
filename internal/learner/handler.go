package learner

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/yeremi777/language-prioritizer/internal/auth"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

type store interface {
	Profile(ctx context.Context, learnerID string) (Profile, error)
	UpdateProfile(ctx context.Context, learnerID string, change ProfileChange) (Profile, error)
	Participations(ctx context.Context, learnerID string) ([]Participation, error)
	AddParticipation(ctx context.Context, learnerID string, input NewParticipation, maxActive int) (Participation, error)
	UpdateParticipation(ctx context.Context, learnerID, code string, change ParticipationChange, maxActive int) (Participation, error)
}

type Require func(func(http.ResponseWriter, *http.Request, auth.Account)) http.HandlerFunc

type Handler struct {
	learners  store
	require   Require
	maxActive int
}

func NewHandler(learners store, require Require, maxActive int) Handler {
	return Handler{learners: learners, require: require, maxActive: maxActive}
}

func (h Handler) Register(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/profile", h.require(h.profile))
	mux.HandleFunc("PATCH /api/v1/profile", h.require(h.updateProfile))
	mux.HandleFunc("GET /api/v1/learner/languages", h.require(h.participations))
	mux.HandleFunc("POST /api/v1/learner/languages", h.require(h.addParticipation))
	mux.HandleFunc("PATCH /api/v1/learner/languages/{code}", h.require(h.updateParticipation))
}

func (h Handler) profile(w http.ResponseWriter, r *http.Request, account auth.Account) {
	p, err := h.learners.Profile(r.Context(), account.LearnerID)
	respond(w, http.StatusOK, p, err)
}

func (h Handler) updateProfile(w http.ResponseWriter, r *http.Request, account auth.Account) {
	change, ok := httpx.DecodeJSON[ProfileChange](w, r)
	if !ok {
		return
	}
	p, err := h.learners.UpdateProfile(r.Context(), account.LearnerID, change)
	respond(w, http.StatusOK, p, err)
}

func (h Handler) participations(w http.ResponseWriter, r *http.Request, account auth.Account) {
	items, err := h.learners.Participations(r.Context(), account.LearnerID)
	respond(w, http.StatusOK, items, err)
}

func (h Handler) addParticipation(w http.ResponseWriter, r *http.Request, account auth.Account) {
	input, ok := httpx.DecodeJSON[NewParticipation](w, r)
	if !ok {
		return
	}
	p, err := h.learners.AddParticipation(r.Context(), account.LearnerID, input, h.maxActive)
	respond(w, http.StatusCreated, p, err)
}

func (h Handler) updateParticipation(w http.ResponseWriter, r *http.Request, account auth.Account) {
	change, ok := httpx.DecodeJSON[ParticipationChange](w, r)
	if !ok {
		return
	}
	p, err := h.learners.UpdateParticipation(r.Context(), account.LearnerID, r.PathValue("code"), change, h.maxActive)
	respond(w, http.StatusOK, p, err)
}

func respond(w http.ResponseWriter, status int, body any, err error) {
	var invalid ValidationError
	var limit LimitError
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	case errors.As(err, &invalid):
		httpx.WriteErrorDetails(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Request has invalid fields.", map[string][]FieldError{"fields": invalid.Fields})
	case errors.As(err, &limit):
		httpx.WriteErrorDetails(w, http.StatusConflict, "ACTIVE_LANGUAGE_LIMIT_REACHED", "The maximum number of active learning languages has been reached.", limit)
	case errors.Is(err, ErrAlreadyAdded):
		httpx.WriteError(w, http.StatusConflict, "LANGUAGE_ALREADY_ADDED", "The language is already in the learner's list.")
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "The learner has no participation in this language.")
	default:
		slog.Error("learner request", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error.")
	}
}
