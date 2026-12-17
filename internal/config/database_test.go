package config

import (
	"strings"
	"testing"
)

func TestInvalidDatabaseSettings(t *testing.T) {
	for _, key := range []string{"DB_HOST", "DB_PORT", "DB_NAME", "DB_USERNAME", "DB_SSLMODE"} {
		t.Run(key, func(t *testing.T) {
			env := func(k string) (string, bool) {
				v := map[string]string{"DB_HOST": "localhost", "DB_PORT": "5432", "DB_NAME": "db", "DB_USERNAME": "user", "DB_SSLMODE": "disable"}[k]
				if k == key {
					v = ""
				}
				return v, v != ""
			}
			_, err := Load(env)
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}
