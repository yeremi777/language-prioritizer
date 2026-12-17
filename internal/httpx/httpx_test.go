package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type pingStub struct{ err error }

func (p *pingStub) Ping(context.Context) error { return p.err }
func TestHealth(t *testing.T) {
	p := &pingStub{}
	h := Handler(p, []byte("openapi: 3.1.0"), nil)
	for _, tc := range []struct {
		err    error
		status int
		body   string
	}{{nil, 200, "{\"status\":\"ok\"}\n"}, {errors.New("offline"), 503, "{\"status\":\"unavailable\"}\n"}, {nil, 200, "{\"status\":\"ok\"}\n"}} {
		p.err = tc.err
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if w.Code != tc.status || w.Body.String() != tc.body {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	}
}
func TestDocsAndErrors(t *testing.T) {
	h := Handler(&pingStub{}, []byte("openapi: 3.1.0"), nil)
	for _, tc := range []struct {
		method, path string
		status       int
		contains     string
	}{{"GET", "/docs/openapi.yaml", 200, "openapi: 3.1.0"}, {"GET", "/docs", 200, "SwaggerUIBundle"}, {"GET", "/missing", 404, "NOT_FOUND"}, {"POST", "/healthz", 405, "METHOD_NOT_ALLOWED"}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
			t.Fatalf("%s %s = %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestMethodNotAllowedListsMethods(t *testing.T) {
	h := Handler(&pingStub{}, nil, func(mux Mux) {
		mux.HandleFunc("POST /items", func(http.ResponseWriter, *http.Request) {})
		mux.HandleFunc("DELETE /items", func(http.ResponseWriter, *http.Request) {})
	})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/items", nil))
	if w.Code != 405 || w.Header().Get("Allow") != "POST, DELETE" || !strings.Contains(w.Body.String(), "METHOD_NOT_ALLOWED") {
		t.Fatalf("status=%d allow=%q body=%s", w.Code, w.Header().Get("Allow"), w.Body.String())
	}
}

func TestDecodeJSON(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}
	for _, tc := range []struct {
		name, input string
		status      int
		code        string
	}{
		{"valid", `{"name":"a"}`, 200, ""},
		{"nul escape", `{"name":"a\u0000b"}`, 422, "VALIDATION_FAILED"},
		{"nul escape after an escaped backslash", `{"name":"\\\u0000"}`, 422, "VALIDATION_FAILED"},
		{"malformed", `{"name":`, 400, "MALFORMED_JSON"},
		{"unknown field", `{"name":"a","extra":1}`, 400, "MALFORMED_JSON"},
		{"trailing", `{"name":"a"} {}`, 400, "MALFORMED_JSON"},
		{"wrong type", `{"name":1}`, 400, "MALFORMED_JSON"},
		{"too large", `{"name":"` + strings.Repeat("a", 1<<20) + `"}`, 413, "PAYLOAD_TOO_LARGE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			got, ok := DecodeJSON[body](w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.input)))
			if tc.status == 200 {
				if !ok || got.Name != "a" {
					t.Fatalf("got = %+v, ok = %v", got, ok)
				}
				return
			}
			if ok || w.Code != tc.status || !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) {
				t.Fatalf("ok=%v status=%d body=%s", ok, w.Code, w.Body.String())
			}
		})
	}
}

func TestOptional(t *testing.T) {
	type body struct {
		Name Optional[string] `json:"name"`
	}
	for _, tc := range []struct {
		input string
		set   bool
		value *string
	}{
		{`{}`, false, nil},
		{`{"name":null}`, true, nil},
		{`{"name":"a"}`, true, new("a")},
	} {
		w := httptest.NewRecorder()
		got, ok := DecodeJSON[body](w, httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(tc.input)))
		if !ok || got.Name.Set != tc.set || (got.Name.Value == nil) != (tc.value == nil) || (tc.value != nil && *got.Name.Value != *tc.value) {
			t.Fatalf("%s: got = %+v, ok = %v", tc.input, got.Name, ok)
		}
	}
	w := httptest.NewRecorder()
	if _, ok := DecodeJSON[body](w, httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(`{"name":1}`))); ok || w.Code != 400 {
		t.Fatalf("wrong type ok=%v status=%d", ok, w.Code)
	}
}

func TestWriteErrorDetails(t *testing.T) {
	w := httptest.NewRecorder()
	WriteErrorDetails(w, 422, "VALIDATION_FAILED", "Request has invalid fields.", map[string]int{"n": 1})
	if w.Code != 422 || strings.TrimSpace(w.Body.String()) != `{"error":{"code":"VALIDATION_FAILED","details":{"n":1},"message":"Request has invalid fields."}}` {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestRootGreets(t *testing.T) {
	h := Handler(&pingStub{}, nil, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != 200 || w.Body.String() != "Hello World" || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" || w.Header().Get("Location") != "" {
		t.Fatalf("root = %d %q %q", w.Code, w.Body.String(), w.Header().Get("Content-Type"))
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", nil))
	if w.Code != 405 || w.Header().Get("Allow") != "GET" {
		t.Fatalf("POST / = %d allow=%q", w.Code, w.Header().Get("Allow"))
	}
}

func TestDocsPage(t *testing.T) {
	h := Handler(&pingStub{}, []byte("openapi: 3.1.0"), nil)
	for _, path := range []string{"/docs", "/docs/", "/docs/index.html"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		body := w.Body.String()
		for _, part := range []string{"<title>Language Prioritizer - Swagger UI</title>", "swagger-ui-standalone-preset.js", "layout: 'StandaloneLayout'", ".dark-mode-toggle { margin-left: auto; }", ".download-url-wrapper { display: none; }", "url: '/docs/openapi.yaml'", "showExtensions: true", "showCommonExtensions: true"} {
			if w.Code != 200 || !strings.Contains(body, part) {
				t.Fatalf("%s status=%d missing %q", path, w.Code, part)
			}
		}
	}
}

func TestWriteValidation(t *testing.T) {
	w := httptest.NewRecorder()
	WriteValidation(w, Invalid(NewFieldError("title", "Must not be blank."), NewFieldError("position", "Must be at least 1.")))
	want := `{"error":{"code":"VALIDATION_FAILED","details":{"fields":[{"field":"title","message":"Must not be blank."},{"field":"position","message":"Must be at least 1."}]},"message":"Request has invalid fields."}}`
	if w.Code != 422 || strings.TrimSpace(w.Body.String()) != want {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestIsUUID(t *testing.T) {
	for input, want := range map[string]bool{
		"6f1c9a3e-0b1d-4c5e-8f2a-1234567890ab": true,
		"6F1C9A3E-0B1D-4C5E-8F2A-1234567890AB": false,
		"":                                     false,
		"6f1c9a3e0b1d4c5e8f2a1234567890ab":     false,
		"6f1c9a3e-0b1d-4c5e-8f2a-1234567890a":  false,
		"6f1c9a3e-0b1d-4c5e-8f2a-1234567890ag": false,
		"not-a-uuid":                           false,
	} {
		if got := IsUUID(input); got != want {
			t.Errorf("IsUUID(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestDecodeJSONKeepsEscapedBackslashBeforeU0000(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}
	w := httptest.NewRecorder()
	got, ok := DecodeJSON[body](w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"\\u0000"}`)))
	if !ok || got.Name != `\u0000` {
		t.Fatalf("got = %q, ok = %v, status = %d", got.Name, ok, w.Code)
	}
}

func TestNulInPathOrQuery(t *testing.T) {
	h := Handler(&pingStub{}, nil, func(mux Mux) {
		mux.HandleFunc("GET /items/{code}", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.PathValue("code"))) })
	})
	for _, tc := range []struct {
		name, target string
		status       int
		want         string
	}{
		{"clean path", "/items/ja-JP", 200, "ja-JP"},
		{"nul in path", "/items/ja%00JP", 404, `"NOT_FOUND"`},
		{"nul in query value", "/items/ja-JP?language_code=ja%00", 422, `"field":"query"`},
		{"nul in query key", "/items/ja-JP?a%00=1", 422, `"field":"query"`},
		{"clean query", "/items/ja-JP?language_code=ja-JP", 200, "ja-JP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.target, nil))
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}
