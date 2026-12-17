package language

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

type listStub struct {
	items []Language
	err   error
}

func (s listStub) List(context.Context) ([]Language, error) { return s.items, s.err }

type pingStub struct{}

func (pingStub) Ping(context.Context) error { return nil }
func TestListLanguages(t *testing.T) {
	handler := httpx.Handler(pingStub{}, nil, func(mux httpx.Mux) {
		NewHandler(listStub{items: []Language{{Code: "id-ID", Name: "Indonesian", Variant: "Indonesia"}}}).Register(mux)
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/languages", nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"code":"id-ID"`) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestListLanguagesFailure(t *testing.T) {
	handler := httpx.Handler(pingStub{}, nil, func(mux httpx.Mux) {
		NewHandler(listStub{err: errors.New("database unavailable")}).Register(mux)
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/languages", nil))
	if response.Code != 500 || !strings.Contains(response.Body.String(), `"code":"INTERNAL_ERROR"`) || strings.Contains(response.Body.String(), "database unavailable") {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestListLanguagesMethod(t *testing.T) {
	handler := httpx.Handler(pingStub{}, nil, func(mux httpx.Mux) {
		NewHandler(listStub{}).Register(mux)
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/languages", nil))
	if response.Code != 405 || response.Header().Get("Allow") != "GET" {
		t.Fatalf("status=%d allow=%q", response.Code, response.Header().Get("Allow"))
	}
}
