//go:build integration

package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yeremi777/language-prioritizer/internal/config"
)

func Create(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	db, err := config.LoadDatabase(os.LookupEnv)
	if err != nil {
		t.Fatal(err)
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	name := "test_language_prioritizer_" + hex.EncodeToString(suffix[:])
	db.Name = "postgres"
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, db.DSN())
	if err != nil {
		t.Fatal(err)
	}
	identifier := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+identifier); err != nil {
		admin.Close(context.Background())
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, "DROP DATABASE "+identifier+" WITH (FORCE)"); err != nil {
			t.Errorf("drop test database: %v", err)
		}
		admin.Close(cleanupCtx)
	})
	db.Name = name
	dsn := db.DSN()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var connectedName string
	if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&connectedName); err != nil {
		t.Fatal(err)
	}
	if connectedName != name || !strings.HasPrefix(connectedName, "test_language_prioritizer_") {
		t.Fatalf("connected to database %q, expected %q", connectedName, name)
	}
	return pool, dsn
}

func MigrationsDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "migrations")
}

func Goose(t *testing.T, dir, dsn, action string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "goose", "-dir", dir, "postgres", dsn, action).CombinedOutput()
}

func Lookup(t *testing.T, pool *pgxpool.Pool) func(string) (string, bool) {
	t.Helper()
	var name string
	if err := pool.QueryRow(context.Background(), "SELECT current_database()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	return func(key string) (string, bool) {
		if key == "DB_NAME" {
			return name, true
		}
		return os.LookupEnv(key)
	}
}

func Migrated(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, dsn := Create(t)
	if out, err := Goose(t, MigrationsDir(), dsn, "up"); err != nil {
		t.Fatalf("goose up: %s: %v", out, err)
	}
	return pool
}
