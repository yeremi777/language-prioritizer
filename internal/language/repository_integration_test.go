//go:build integration

package language

import (
	"context"
	"reflect"
	"testing"

	"github.com/yeremi777/language-prioritizer/internal/database/dbtest"
)

func TestSeed(t *testing.T) {
	pool := dbtest.Migrated(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	if inserted, err := repo.Seed(ctx); err != nil || inserted != 6 {
		t.Fatalf("first seed inserted %d, error = %v", inserted, err)
	}
	want := []Language{
		{Code: "en", Name: "English", Variant: ""},
		{Code: "id-ID", Name: "Indonesian", Variant: "Indonesia"},
		{Code: "ja-JP", Name: "Japanese", Variant: ""},
		{Code: "nl-NL", Name: "Dutch", Variant: "Netherlands"},
		{Code: "yue-HK", Name: "Cantonese", Variant: "Hong Kong, Traditional Chinese"},
		{Code: "zh-CN", Name: "Mandarin", Variant: "Simplified Chinese"},
	}
	if got, err := repo.List(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("catalogue = %+v, error = %v", got, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE languages SET name = 'Nihongo' WHERE code = 'ja-JP'"); err != nil {
		t.Fatal(err)
	}
	if inserted, err := repo.Seed(ctx); err != nil || inserted != 0 {
		t.Fatalf("second seed inserted %d, error = %v", inserted, err)
	}
	want[2].Name = "Nihongo"
	if got, err := repo.List(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("catalogue after reseed = %+v, error = %v", got, err)
	}
}
