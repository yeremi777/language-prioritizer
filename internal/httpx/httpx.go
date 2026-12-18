package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Pinger interface{ Ping(context.Context) error }

type Mux interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

func Handler(db Pinger, spec []byte, register func(Mux)) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		if db.Ping(ctx) != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("{\"status\":\"unavailable\"}\n"))
			return
		}
		_, _ = w.Write([]byte("{\"status\":\"ok\"}\n"))
	})
	mux.HandleFunc("GET /docs/openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(spec)
	})
	for _, pattern := range []string{"GET /docs", "GET /docs/{$}", "GET /docs/index.html"} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(docsPage))
		})
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("Hello World"))
	})
	if register != nil {
		register(mux)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.ContainsRune(r.URL.Path, 0) {
			WriteError(w, http.StatusNotFound, "NOT_FOUND", "Route was not found.")
			return
		}
		if queryHasNUL(r.URL.Query()) {
			WriteValidation(w, Invalid(NewFieldError("query", nulMessage)))
			return
		}
		_, pattern := mux.Handler(r)
		if pattern == "" {
			var allowed []string
			for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
				if _, p := mux.Handler(&http.Request{Method: method, URL: r.URL}); p != "" {
					allowed = append(allowed, method)
				}
			}
			if len(allowed) > 0 {
				w.Header().Set("Allow", strings.Join(allowed, ", "))
				WriteError(w, 405, "METHOD_NOT_ALLOWED", "Method is not allowed on this route.")
				return
			}
			WriteError(w, 404, "NOT_FOUND", "Route was not found.")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

type errorBody[D any] struct {
	Error errorPayload[D] `json:"error"`
}

type errorPayload[D any] struct {
	Code    string `json:"code"`
	Details *D     `json:"details,omitempty"`
	Message string `json:"message"`
}

func WriteError(w http.ResponseWriter, status int, code, message string) {
	writeError[struct{}](w, status, code, message, nil)
}

func writeError[D any](w http.ResponseWriter, status int, code, message string, details *D) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorBody[D]{Error: errorPayload[D]{Code: code, Details: details, Message: message}})
}

const docsPage = `<!DOCTYPE html>
<html>
<head>
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<link type="text/css" rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css">
<title>Language Prioritizer - Swagger UI</title>
<link rel="icon" type="image/png" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/favicon-32x32.png" sizes="32x32">
<link rel="icon" type="image/png" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/favicon-16x16.png" sizes="16x16">
<style>
#swagger-ui .topbar .download-url-wrapper { display: none; }
#swagger-ui .topbar .dark-mode-toggle { margin-left: auto; }
</style>
</head>
<body>
<div id="swagger-ui"></div>
<script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
<script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-standalone-preset.js"></script>
<script>
const ui = SwaggerUIBundle({
  url: '/docs/openapi.yaml',
  dom_id: '#swagger-ui',
  deepLinking: true,
  showExtensions: true,
  showCommonExtensions: true,
  presets: [
    SwaggerUIBundle.presets.apis,
    SwaggerUIStandalonePreset
  ],
  plugins: [
    SwaggerUIBundle.plugins.DownloadUrl
  ],
  layout: 'StandaloneLayout',
})
</script>
</body>
</html>
`

func DecodeJSON[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var value T
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err == nil {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		err = decoder.Decode(&value)
		if err == nil && decoder.Decode(&struct{}{}) != io.EOF {
			err = errors.New("trailing data")
		}
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			WriteError(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Request body exceeds 1 MiB.")
		} else {
			WriteError(w, http.StatusBadRequest, "MALFORMED_JSON", "Request body is not valid JSON for this operation.")
		}
		return value, false
	}
	if hasEscapedNUL(raw) {
		WriteValidation(w, Invalid(NewFieldError("body", nulMessage)))
		return value, false
	}
	return value, true
}

const nulMessage = "Text must not contain NUL characters."

func hasEscapedNUL(raw []byte) bool {
	escape := []byte(`\u0000`)
	for offset := 0; ; {
		i := bytes.Index(raw[offset:], escape)
		if i < 0 {
			return false
		}
		i += offset
		backslashes := 0
		for j := i - 1; j >= 0 && raw[j] == '\\'; j-- {
			backslashes++
		}
		if backslashes%2 == 0 {
			return true
		}
		offset = i + 1
	}
}

func queryHasNUL(query url.Values) bool {
	for key, values := range query {
		if strings.ContainsRune(key, 0) || slices.ContainsFunc(values, func(v string) bool { return strings.ContainsRune(v, 0) }) {
			return true
		}
	}
	return false
}

func WriteErrorDetails[D any](w http.ResponseWriter, status int, code, message string, details D) {
	writeError(w, status, code, message, &details)
}

type Optional[T any] struct {
	Set   bool
	Value *T
}

func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	if string(data) == "null" {
		o.Value = nil
		return nil
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	o.Value = &value
	return nil
}

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func NewFieldError(field, message string) FieldError {
	return FieldError{Field: field, Message: message}
}

type ValidationError struct{ Fields []FieldError }

func Invalid(fields ...FieldError) ValidationError { return ValidationError{Fields: fields} }

func (v ValidationError) Error() string { return strconv.Itoa(len(v.Fields)) + " invalid fields" }

func WriteValidation(w http.ResponseWriter, v ValidationError) {
	WriteErrorDetails(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Request has invalid fields.", map[string][]FieldError{"fields": v.Fields})
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func IsUUID(value string) bool { return uuidPattern.MatchString(value) }
