package config

import (
	"strconv"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	base := map[string]string{"DB_HOST": "127.0.0.1", "DB_PORT": "5432", "DB_NAME": "language_prioritizer", "DB_USERNAME": "postgres", "DB_SSLMODE": "disable", "JWT_SECRET": strings.Repeat("s", 32)}
	for _, tc := range []struct {
		name, value string
		set         bool
		want        int
		invalid     bool
	}{
		{name: "default", want: 5},
		{name: "zero", value: "0", set: true},
		{name: "three", value: "3", set: true, want: 3},
		{name: "above five", value: "12", set: true, want: 12},
		{name: "maximum", value: strconv.Itoa(int(^uint(0) >> 1)), set: true, want: int(^uint(0) >> 1)},
		{name: "empty", set: true, invalid: true},
		{name: "space", value: " 5", set: true, invalid: true},
		{name: "negative", value: "-1", set: true, invalid: true},
		{name: "bad", value: "five", set: true, invalid: true},
		{name: "overflow", value: "999999999999999999999999999999", set: true, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := func(k string) (string, bool) {
				if k == "MAX_ACTIVE_LANGUAGES" && tc.set {
					return tc.value, true
				}
				v, ok := base[k]
				return v, ok
			}
			got, err := Load(env)
			if tc.invalid {
				if err == nil || !strings.Contains(err.Error(), "MAX_ACTIVE_LANGUAGES") {
					t.Fatalf("error = %v", err)
				}
				return
			}
			if err != nil || got.MaxActiveLanguages != tc.want || got.Port != 8080 {
				t.Fatalf("got = %+v, error = %v", got, err)
			}
		})
	}
}

func TestBindAddress(t *testing.T) {
	base := map[string]string{"DB_HOST": "127.0.0.1", "DB_PORT": "5432", "DB_NAME": "language_prioritizer", "DB_USERNAME": "postgres", "DB_SSLMODE": "disable", "JWT_SECRET": "secret"}
	for _, tc := range []struct {
		value string
		want  string
		bad   bool
	}{{"", "127.0.0.1", false}, {"0.0.0.0", "0.0.0.0", false}, {"::1", "::1", false}, {"bad host", "", true}} {
		env := func(k string) (string, bool) {
			if k == "APP_BIND_ADDRESS" && tc.value != "" {
				return tc.value, true
			}
			v, ok := base[k]
			return v, ok
		}
		got, err := Load(env)
		if tc.bad {
			if err == nil {
				t.Fatalf("%q was accepted", tc.value)
			}
		} else if err != nil || got.BindAddress != tc.want {
			t.Fatalf("address %q: %+v, %v", tc.value, got, err)
		}
	}
}

func TestJWTSecret(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		set, valid  bool
	}{
		{name: "plain string", value: "plain secret", set: true, valid: true},
		{name: "one character", value: "s", set: true, valid: true},
		{name: "long", value: strings.Repeat("s", 64), set: true, valid: true},
		{name: "absent"},
		{name: "empty", set: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := func(k string) (string, bool) {
				if k == "JWT_SECRET" {
					return tc.value, tc.set
				}
				v, ok := map[string]string{"DB_HOST": "localhost", "DB_PORT": "5432", "DB_NAME": "db", "DB_USERNAME": "user", "DB_SSLMODE": "disable"}[k]
				return v, ok
			}
			got, err := Load(env)
			if tc.valid {
				if err != nil || string(got.JWTSecret) != tc.value {
					t.Fatalf("got = %q, error = %v", got.JWTSecret, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "JWT_SECRET") || (tc.value != "" && strings.Contains(err.Error(), tc.value)) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}
