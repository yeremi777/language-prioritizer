package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yeremi777/language-prioritizer/docs"
	"github.com/yeremi777/language-prioritizer/internal/auth"
	"github.com/yeremi777/language-prioritizer/internal/config"
	"github.com/yeremi777/language-prioritizer/internal/database"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
	"github.com/yeremi777/language-prioritizer/internal/language"
	"github.com/yeremi777/language-prioritizer/internal/learner"
	"github.com/yeremi777/language-prioritizer/internal/learningpath"
	"github.com/yeremi777/language-prioritizer/internal/planner"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api failed", "reason", err)
		os.Exit(1)
	}
}
func register(mux httpx.Mux, pool *pgxpool.Pool, cfg config.Config) {
	language.NewHandler(language.NewRepository(pool)).Register(mux)
	authHandler := auth.NewHandler(auth.NewRepository(pool), cfg.JWTSecret)
	authHandler.Register(mux)
	learner.NewHandler(learner.NewRepository(pool), authHandler.Require, cfg.MaxActiveLanguages).Register(mux)
	learningpath.NewHandler(learningpath.NewRepository(pool), authHandler.Require).Register(mux)
	planner.NewHandler(pool, authHandler.Require).Register(mux)
}

func run() error {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := database.Open(ctx, cfg.Database.DSN())
	if err != nil {
		return err
	}
	defer pool.Close()
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = database.CheckPoolMigrations(checkCtx, pool)
	cancel()
	if err != nil {
		return err
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port))
	srv := &http.Server{Addr: addr, Handler: httpx.Handler(pool, docs.Spec(), func(mux httpx.Mux) {
		register(mux, pool, cfg)
	}), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("bind API: %w", err)
	}
	stop, stopCancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopCancel()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	slog.Info("api listening", "url", "http://"+addr)
	select {
	case err = <-served:
		return err
	case <-stop.Done():
	}
	drain, drainCancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer drainCancel()
	if err = srv.Shutdown(drain); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err = <-served; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	slog.Info("api stopped")
	return nil
}
