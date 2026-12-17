package learningpath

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
	CreatePath(ctx context.Context, learnerID string, input NewPath) (Path, error)
	Paths(ctx context.Context, learnerID, languageCode string) ([]Path, error)
	Path(ctx context.Context, learnerID, id string) (Path, error)
	UpdatePath(ctx context.Context, learnerID, id string, change PathChange) (Path, error)
	AddNode(ctx context.Context, learnerID, pathID string, input NewNode) (Node, error)
	Nodes(ctx context.Context, learnerID, pathID string) ([]Node, error)
	Node(ctx context.Context, learnerID, id string) (Node, error)
	UpdateNode(ctx context.Context, learnerID, id string, change NodeChange) (Node, error)
	AddPrerequisite(ctx context.Context, learnerID, nodeID, prerequisiteID string) (Node, error)
	RemovePrerequisite(ctx context.Context, learnerID, nodeID, prerequisiteID string) error
	SetCompletion(ctx context.Context, learnerID, nodeID string, completed bool) (Node, error)
	EligibleActivities(ctx context.Context, learnerID, languageCode string) ([]Node, error)
}

type Handler struct {
	paths   store
	guarded auth.Guard
}

func NewHandler(paths store, guard auth.Guard) Handler { return Handler{paths: paths, guarded: guard} }

func (h Handler) Register(mux httpx.Mux) {
	mux.HandleFunc("POST /api/v1/learning-paths", h.guarded(h.createPath))
	mux.HandleFunc("GET /api/v1/learning-paths", h.guarded(h.listPaths))
	mux.HandleFunc("GET /api/v1/learning-paths/{id}", h.guarded(h.getPath))
	mux.HandleFunc("PATCH /api/v1/learning-paths/{id}", h.guarded(h.updatePath))
	mux.HandleFunc("POST /api/v1/learning-paths/{id}/nodes", h.guarded(h.addNode))
	mux.HandleFunc("GET /api/v1/learning-paths/{id}/nodes", h.guarded(h.listNodes))
	mux.HandleFunc("GET /api/v1/learning-nodes/{id}", h.guarded(h.getNode))
	mux.HandleFunc("PATCH /api/v1/learning-nodes/{id}", h.guarded(h.updateNode))
	mux.HandleFunc("POST /api/v1/learning-nodes/{id}/prerequisites", h.guarded(h.addPrerequisite))
	mux.HandleFunc("DELETE /api/v1/learning-nodes/{id}/prerequisites/{prerequisite_id}", h.guarded(h.removePrerequisite))
	mux.HandleFunc("PUT /api/v1/learning-nodes/{id}/completion", h.guarded(h.complete))
	mux.HandleFunc("DELETE /api/v1/learning-nodes/{id}/completion", h.guarded(h.reopen))
	mux.HandleFunc("GET /api/v1/learner/languages/{code}/eligible-activities", h.guarded(h.eligibleActivities))
}

func (h Handler) createPath(w http.ResponseWriter, r *http.Request, account auth.Account) {
	input, ok := httpx.DecodeJSON[NewPath](w, r)
	if !ok {
		return
	}
	path, err := h.paths.CreatePath(r.Context(), account.LearnerID, input)
	respond(w, http.StatusCreated, path, err)
}

func (h Handler) listPaths(w http.ResponseWriter, r *http.Request, account auth.Account) {
	paths, err := h.paths.Paths(r.Context(), account.LearnerID, r.URL.Query().Get("language_code"))
	respond(w, http.StatusOK, paths, err)
}

func (h Handler) getPath(w http.ResponseWriter, r *http.Request, account auth.Account) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	path, err := h.paths.Path(r.Context(), account.LearnerID, id)
	respond(w, http.StatusOK, path, err)
}

func (h Handler) updatePath(w http.ResponseWriter, r *http.Request, account auth.Account) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	change, ok := httpx.DecodeJSON[PathChange](w, r)
	if !ok {
		return
	}
	path, err := h.paths.UpdatePath(r.Context(), account.LearnerID, id, change)
	respond(w, http.StatusOK, path, err)
}

func (h Handler) addNode(w http.ResponseWriter, r *http.Request, account auth.Account) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	input, ok := httpx.DecodeJSON[NewNode](w, r)
	if !ok {
		return
	}
	node, err := h.paths.AddNode(r.Context(), account.LearnerID, id, input)
	respond(w, http.StatusCreated, node, err)
}

func (h Handler) listNodes(w http.ResponseWriter, r *http.Request, account auth.Account) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	nodes, err := h.paths.Nodes(r.Context(), account.LearnerID, id)
	respond(w, http.StatusOK, nodes, err)
}

func (h Handler) getNode(w http.ResponseWriter, r *http.Request, account auth.Account) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	node, err := h.paths.Node(r.Context(), account.LearnerID, id)
	respond(w, http.StatusOK, node, err)
}

func (h Handler) updateNode(w http.ResponseWriter, r *http.Request, account auth.Account) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	change, ok := httpx.DecodeJSON[NodeChange](w, r)
	if !ok {
		return
	}
	node, err := h.paths.UpdateNode(r.Context(), account.LearnerID, id, change)
	respond(w, http.StatusOK, node, err)
}

func (h Handler) addPrerequisite(w http.ResponseWriter, r *http.Request, account auth.Account) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	input, ok := httpx.DecodeJSON[PrerequisiteInput](w, r)
	if !ok {
		return
	}
	if !httpx.IsUUID(input.PrerequisiteID) {
		httpx.WriteValidation(w, httpx.Invalid(httpx.NewFieldError("prerequisite_id", "Must be a learning node ID.")))
		return
	}
	node, err := h.paths.AddPrerequisite(r.Context(), account.LearnerID, id, input.PrerequisiteID)
	respond(w, http.StatusOK, node, err)
}

func (h Handler) removePrerequisite(w http.ResponseWriter, r *http.Request, account auth.Account) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	prerequisiteID, ok := pathID(w, r, "prerequisite_id")
	if !ok {
		return
	}
	if err := h.paths.RemovePrerequisite(r.Context(), account.LearnerID, id, prerequisiteID); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h Handler) complete(w http.ResponseWriter, r *http.Request, account auth.Account) {
	h.setCompletion(w, r, account, true)
}

func (h Handler) reopen(w http.ResponseWriter, r *http.Request, account auth.Account) {
	h.setCompletion(w, r, account, false)
}

func (h Handler) setCompletion(w http.ResponseWriter, r *http.Request, account auth.Account, completed bool) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	node, err := h.paths.SetCompletion(r.Context(), account.LearnerID, id, completed)
	respond(w, http.StatusOK, node, err)
}

func (h Handler) eligibleActivities(w http.ResponseWriter, r *http.Request, account auth.Account) {
	nodes, err := h.paths.EligibleActivities(r.Context(), account.LearnerID, r.PathValue("code"))
	respond(w, http.StatusOK, nodes, err)
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	id := r.PathValue(name)
	if !httpx.IsUUID(id) {
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Resource was not found.")
		return "", false
	}
	return id, true
}

func respond[T any](w http.ResponseWriter, status int, body T, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, err error) {
	var invalid httpx.ValidationError
	switch {
	case errors.As(err, &invalid):
		httpx.WriteValidation(w, invalid)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Resource was not found.")
	case errors.Is(err, ErrCycle):
		httpx.WriteError(w, http.StatusConflict, "PREREQUISITE_CYCLE", "The prerequisites would form a dependency that can never be satisfied.")
	case errors.Is(err, ErrPathSelected):
		httpx.WriteError(w, http.StatusConflict, "PATH_SELECTED", "The path is selected by a language and cannot be archived.")
	default:
		slog.Error("learning path request", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error.")
	}
}
