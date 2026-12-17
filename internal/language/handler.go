package language

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

type store interface {
	List(context.Context) ([]Language, error)
}

type Handler struct{ languages store }

func NewHandler(languages store) Handler { return Handler{languages: languages} }

func (h Handler) Register(mux httpx.Mux) {
	mux.HandleFunc("GET /api/v1/languages", h.list)
}

func (h Handler) list(w http.ResponseWriter, r *http.Request) {
	items, err := h.languages.List(r.Context())
	if err != nil {
		slog.Error("list languages", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error.")
		return
	}
	if items == nil {
		items = []Language{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(items)
}
