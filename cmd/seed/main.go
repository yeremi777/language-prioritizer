package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/config"
	"github.com/yeremi777/language-prioritizer/internal/database"
	"github.com/yeremi777/language-prioritizer/internal/language"
)

func main() {
	if err := run(); err != nil {
		slog.Error("seed failed", "reason", err)
		os.Exit(1)
	}
}

func run() error {
	db, err := config.LoadDatabase(os.LookupEnv)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, db.DSN())
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := database.CheckPoolMigrations(ctx, pool); err != nil {
		return err
	}
	inserted, err := language.NewRepository(pool).Seed(ctx)
	if err != nil {
		return err
	}
	slog.Info("language catalogue seeded", "inserted", inserted)
	return nil
}
