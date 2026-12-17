//go:build integration

package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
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
	for _, table := range []string{"users", "user_sessions", "learners", "languages", "learner_languages", "learning_paths", "learning_nodes", "learning_node_prerequisites"} {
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
	checkLearningPathSchema(t, ctx, pool)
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

func checkLearningPathSchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	const owner = "00000000-0000-0000-0000-000000000001"
	exec := func(sql string, args ...any) error {
		_, err := pool.Exec(ctx, sql, args...)
		return err
	}
	var ownerPath, otherPath string
	if err := pool.QueryRow(ctx, "INSERT INTO learning_paths (learner_id, language_code, title) VALUES ($1, 'ja-JP', 'Genki') RETURNING id", owner).Scan(&ownerPath); err != nil {
		t.Fatal(err)
	}
	if err := exec("INSERT INTO learning_paths (learner_id, language_code, title) VALUES ($1, 'ja-JP', ' ')", owner); err == nil {
		t.Fatal("blank path title was accepted")
	}
	selectPath := "UPDATE learner_languages SET learning_path_id = $1 WHERE learner_id = $2 AND language_code = $3"
	if err := exec(selectPath, ownerPath, owner, "ja-JP"); err != nil {
		t.Fatalf("own path of the same language was rejected: %v", err)
	}
	if err := exec(selectPath, ownerPath, owner, "id-ID"); err == nil {
		t.Fatal("path of another language was selected")
	}
	if err := exec("INSERT INTO users (id, email, password_hash, first_name) VALUES ('00000000-0000-0000-0000-0000000000a2', 'other@example.com', 'hash', 'Other')"); err != nil {
		t.Fatal(err)
	}
	if err := exec("INSERT INTO learners (id, user_id, time_zone) VALUES ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-0000000000a2', 'UTC')"); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO learning_paths (learner_id, language_code, title) VALUES ('00000000-0000-0000-0000-000000000003', 'ja-JP', 'Other') RETURNING id").Scan(&otherPath); err != nil {
		t.Fatal(err)
	}
	if err := exec(selectPath, otherPath, owner, "ja-JP"); err == nil {
		t.Fatal("path of another learner was selected")
	}

	insertNode := "INSERT INTO learning_nodes (path_id, parent_id, node_type, title, position, estimated_minutes) VALUES ($1, $2, $3, 'Node', 1, $4) RETURNING id"
	node := func(pathID string, parent *string, nodeType string, minutes *int) (string, error) {
		var id string
		err := pool.QueryRow(ctx, insertNode, pathID, parent, nodeType, minutes).Scan(&id)
		return id, err
	}
	unit, err := node(ownerPath, nil, "unit", nil)
	if err != nil {
		t.Fatalf("group without minutes was rejected: %v", err)
	}
	lesson, err := node(ownerPath, &unit, "lesson", new(30))
	if err != nil {
		t.Fatalf("activity under a group was rejected: %v", err)
	}
	if _, err := node(ownerPath, nil, "unit", new(30)); err == nil {
		t.Fatal("group with minutes was accepted")
	}
	if _, err := node(ownerPath, nil, "lesson", nil); err == nil {
		t.Fatal("activity without minutes was accepted")
	}
	if _, err := node(ownerPath, nil, "lesson", new(0)); err == nil {
		t.Fatal("activity with zero minutes was accepted")
	}
	if _, err := node(ownerPath, nil, "chapter", nil); err == nil {
		t.Fatal("unknown node type was accepted")
	}
	otherUnit, err := node(otherPath, nil, "unit", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := node(ownerPath, &otherUnit, "lesson", new(30)); err == nil {
		t.Fatal("parent from another path was accepted")
	}
	if err := exec("UPDATE learning_nodes SET completed_at = now() WHERE id = $1", unit); err == nil {
		t.Fatal("group completion was accepted")
	}
	if err := exec("UPDATE learning_nodes SET completed_at = now() WHERE id = $1", lesson); err != nil {
		t.Fatalf("activity completion was rejected: %v", err)
	}
	sibling, err := node(ownerPath, nil, "lesson", new(15))
	if err != nil {
		t.Fatal(err)
	}
	addEdge := "INSERT INTO learning_node_prerequisites (path_id, node_id, prerequisite_id) VALUES ($1, $2, $3)"
	if err := exec(addEdge, ownerPath, sibling, lesson); err != nil {
		t.Fatalf("edge inside a path was rejected: %v", err)
	}
	if err := exec(addEdge, ownerPath, sibling, lesson); err == nil {
		t.Fatal("duplicate edge was accepted")
	}
	if err := exec(addEdge, ownerPath, sibling, sibling); err == nil {
		t.Fatal("self edge was accepted")
	}
	if err := exec(addEdge, ownerPath, sibling, otherUnit); err == nil {
		t.Fatal("edge across paths was accepted")
	}
}
