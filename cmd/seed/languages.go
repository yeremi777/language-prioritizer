package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yeremi777/language-prioritizer/internal/language"
)

func seedLanguages(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	inserted, err := language.NewRepository(pool).Seed(ctx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d languages inserted", inserted), nil
}
