package main

import (
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yeremi777/language-prioritizer/internal/config"
	"gopkg.in/yaml.v3"
)

type recorder struct{ patterns []string }

func (r *recorder) HandleFunc(pattern string, _ func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
}

func documentedRoutes(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	var routes []string
	for path, ops := range spec.Paths {
		for method := range ops {
			routes = append(routes, strings.ToUpper(method)+" "+path)
		}
	}
	return routes
}

func TestEveryRouteIsDocumentedAndEveryDocumentedRouteExists(t *testing.T) {
	rec := &recorder{}
	register(rec, nil, config.Config{})
	if len(rec.patterns) == 0 {
		t.Fatal("register registered nothing")
	}
	documented := documentedRoutes(t)
	servedByHTTPX := []string{"GET /", "GET /healthz"}
	for _, p := range rec.patterns {
		if !slices.Contains(documented, p) {
			t.Errorf("%s is registered but not in docs/openapi.yaml", p)
		}
	}
	for _, d := range documented {
		if !slices.Contains(rec.patterns, d) && !slices.Contains(servedByHTTPX, d) {
			t.Errorf("%s is in docs/openapi.yaml but not registered", d)
		}
	}
}
