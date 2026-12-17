//go:build integration

package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/database/dbtest"
	"github.com/yeremi777/language-prioritizer/internal/language"
)

func TestGooseLifecycle(t *testing.T) {
	pool, dsn := dbtest.Create(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := pool.Exec(ctx, "DROP TABLE IF EXISTS goose_db_version")
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckPoolMigrations(ctx, pool); err == nil || !strings.Contains(err.Error(), "make migrate-up") {
		t.Fatalf("fresh check = %v", err)
	}
	migrations := dbtest.MigrationsDir()
	goose := func(action string) {
		t.Helper()
		if out, err := dbtest.Goose(t, migrations, dsn, action); err != nil {
			t.Fatalf("goose %s: %s: %v", action, out, err)
		}
	}
	goose("up")
	for _, table := range []string{"users", "user_sessions", "learners", "languages", "learner_languages"} {
		var exists bool
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil || !exists {
			t.Fatalf("product table %s is missing: %v", table, err)
		}
	}
	if _, err := pool.Exec(ctx, "INSERT INTO learners (id, time_zone) VALUES ('00000000-0000-0000-0000-000000000009', 'Asia/Jakarta')"); err == nil {
		t.Fatal("learner without a user was accepted")
	}
	if _, err := pool.Exec(ctx, "INSERT INTO users (email, password_hash) VALUES ('nameless@example.com', 'hash')"); err == nil {
		t.Fatal("user without a first name was accepted")
	}
	if _, err := pool.Exec(ctx, "INSERT INTO users (id, email, password_hash, first_name) VALUES ('00000000-0000-0000-0000-0000000000a1', 'owner@example.com', 'hash', 'Owner')"); err != nil {
		t.Fatal(err)
	}
	var timestampColumns int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM information_schema.columns WHERE table_name IN ('users', 'learners', 'learner_languages') AND column_name IN ('created_at', 'updated_at') AND is_nullable = 'NO' AND column_default IS NOT NULL").Scan(&timestampColumns); err != nil || timestampColumns != 6 {
		t.Fatalf("timestamp columns = %d, error = %v", timestampColumns, err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO learners (id, user_id, time_zone) VALUES ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-0000000000a1', 'Asia/Jakarta')"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO learners (id, user_id, time_zone) VALUES ('00000000-0000-0000-0000-000000000002', '00000000-0000-0000-0000-0000000000a1', 'UTC')"); err == nil {
		t.Fatal("second learner for one user was accepted")
	}
	if _, err := pool.Exec(ctx, "INSERT INTO languages (code, name) VALUES ('ja-JP', 'Japanese')"); err != nil {
		t.Fatal(err)
	}
	insertParticipation := "INSERT INTO learner_languages (learner_id, language_code, mode, priority_rank) VALUES ('00000000-0000-0000-0000-000000000001', 'ja-JP', 'active', $1)"
	if _, err := pool.Exec(ctx, insertParticipation, 0); err == nil {
		t.Fatal("priority rank 0 was accepted")
	}
	if _, err := pool.Exec(ctx, insertParticipation, 1); err != nil {
		t.Fatalf("positive priority rank was rejected: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO languages (code, name) VALUES ('id-ID', 'Indonesian')"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO learner_languages (learner_id, language_code, mode) VALUES ('00000000-0000-0000-0000-000000000001', 'id-ID', 'native')"); err != nil {
		t.Fatalf("native language without a rank was rejected: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO languages (code, name) VALUES ('zh-CN', 'Mandarin')"); err != nil {
		t.Fatal(err)
	}
	languages, err := language.NewRepository(pool).List(ctx)
	if err != nil || len(languages) != 3 || languages[0].Code != "id-ID" || languages[1].Code != "ja-JP" || languages[2].Code != "zh-CN" {
		t.Fatalf("languages = %+v, error = %v", languages, err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO learner_languages (learner_id, language_code, mode) VALUES ('00000000-0000-0000-0000-000000000001', 'zh-CN', 'active')"); err == nil {
		t.Fatal("active language without a rank was accepted")
	}
	if _, err := pool.Exec(ctx, "INSERT INTO learner_languages (learner_id, language_code, mode, priority_rank) VALUES ('00000000-0000-0000-0000-000000000001', 'zh-CN', 'active', 1)"); err == nil {
		t.Fatal("duplicate active rank was accepted")
	}
	if err := CheckPoolMigrations(ctx, pool); err != nil {
		t.Fatal(err)
	}
	goose("up")
	if err := CheckPoolMigrations(ctx, pool); err != nil {
		t.Fatal(err)
	}
	goose("down")
	if err := CheckPoolMigrations(ctx, pool); err == nil || !strings.Contains(err.Error(), "make migrate-up") {
		t.Fatalf("down check = %v", err)
	}
	goose("up")
	brokenDir := t.TempDir()
	product, err := os.ReadFile(filepath.Join(migrations, "20261217073321_create_learner_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenDir, "20261217073321_create_learner_schema.sql"), product, 0600); err != nil {
		t.Fatal(err)
	}
	broken := []byte("-- +goose Up\nCREATE TABLE migration_should_rollback (id integer);\nSELECT 1 / 0;\n-- +goose Down\nDROP TABLE migration_should_rollback;\n")
	if err := os.WriteFile(filepath.Join(brokenDir, "20261218000000_failure.sql"), broken, 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := dbtest.Goose(t, brokenDir, dsn, "up"); err == nil {
		t.Fatalf("failing migration succeeded: %s", output)
	}
	var failedVersionCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM goose_db_version WHERE version_id = 20261218000000 AND is_applied").Scan(&failedVersionCount); err != nil {
		t.Fatal(err)
	}
	if failedVersionCount != 0 {
		t.Fatal("failed migration was marked applied")
	}
	var rolledBack bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('migration_should_rollback') IS NULL").Scan(&rolledBack); err != nil || !rolledBack {
		t.Fatalf("failed migration left a table: %v", err)
	}
}
