package main

import (
	"reflect"
	"strings"
	"testing"
)

func lookupFrom(values map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := values[k]; return v, ok }
}

func TestParseNames(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		want    []string
		invalid bool
	}{
		{name: "no flag selects all", args: nil, want: nil},
		{name: "double dash", args: []string{"--name=languages"}, want: []string{"languages"}},
		{name: "single dash", args: []string{"-name", "languages"}, want: []string{"languages"}},
		{name: "comma list", args: []string{"--name=languages, other"}, want: []string{"languages", "other"}},
		{name: "repeated flag", args: []string{"--name=languages", "--name=other"}, want: []string{"languages", "other"}},
		{name: "empty value", args: []string{"--name="}, invalid: true},
		{name: "empty list item", args: []string{"--name=languages,"}, invalid: true},
		{name: "positional argument", args: []string{"languages"}, invalid: true},
		{name: "unknown flag", args: []string{"--only=languages"}, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseNames(tc.args)
			if tc.invalid != (err != nil) || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("names = %v, error = %v", got, err)
			}
		})
	}
}

func TestRunRejectsAnUnknownSeedBeforeConnecting(t *testing.T) {
	err := run(lookupFrom(nil), []string{"nope"})
	if err == nil || !strings.Contains(err.Error(), `unknown seed "nope"`) || !strings.Contains(err.Error(), "languages") || strings.Contains(err.Error(), "DB_HOST") {
		t.Fatalf("error = %v", err)
	}
}

func TestRunRequiresDatabaseSettings(t *testing.T) {
	if err := run(lookupFrom(nil), nil); err == nil || !strings.Contains(err.Error(), "DB_HOST") {
		t.Fatalf("error = %v", err)
	}
}

func TestRunFailsWhenTheDatabaseIsUnreachable(t *testing.T) {
	err := run(lookupFrom(map[string]string{"DB_HOST": "127.0.0.1", "DB_PORT": "1", "DB_NAME": "language_prioritizer", "DB_USERNAME": "postgres", "DB_PASSWORD": "hunter2-secret", "DB_SSLMODE": "disable"}), []string{"languages"})
	if err == nil || !strings.Contains(err.Error(), "database connection failed") || strings.Contains(err.Error(), "hunter2-secret") {
		t.Fatalf("error = %v", err)
	}
}
