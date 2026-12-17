//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/database/dbtest"
)

func TestRunSeedsTheCatalogueOnce(t *testing.T) {
	pool := dbtest.Migrated(t)
	lookup := dbtest.Lookup(t, pool)
	for i, names := range [][]string{nil, {"languages"}} {
		if err := run(lookup, names); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var languages int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM languages").Scan(&languages); err != nil || languages != 6 {
		t.Fatalf("languages = %d, error = %v", languages, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE languages SET name = 'Nihongo' WHERE code = 'ja-JP'"); err != nil {
		t.Fatal(err)
	}
	if err := run(lookup, []string{"languages"}); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := pool.QueryRow(ctx, "SELECT name FROM languages WHERE code = 'ja-JP'").Scan(&name); err != nil || name != "Nihongo" {
		t.Fatalf("name = %q, error = %v", name, err)
	}
}

func TestRunRefusesAPendingMigration(t *testing.T) {
	pool, _ := dbtest.Create(t)
	if err := run(dbtest.Lookup(t, pool), nil); err == nil {
		t.Fatal("seed ran against a database without migrations")
	}
}
