package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yeremi777/language-prioritizer/internal/config"
	"github.com/yeremi777/language-prioritizer/internal/database"
)

type seed struct {
	name string
	run  func(ctx context.Context, pool *pgxpool.Pool) (string, error)
}

var seeds = []seed{
	{"languages", seedLanguages},
}

func main() {
	names, err := parseNames(os.Args[1:])
	if err == nil {
		err = run(os.LookupEnv, names)
	}
	if err != nil {
		slog.Error("seed failed", "reason", err)
		os.Exit(1)
	}
}

func parseNames(args []string) ([]string, error) {
	var names []string
	flags := flag.NewFlagSet("seed", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Func("name", "comma-separated seed names, all seeds when absent", func(value string) error {
		for _, name := range strings.Split(value, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				return errors.New("seed name is empty")
			}
			names = append(names, name)
		}
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return nil, err
	}
	if flags.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q, use --name=<seed>", flags.Arg(0))
	}
	return names, nil
}

func run(lookup func(string) (string, bool), names []string) error {
	selected, err := selectSeeds(names)
	if err != nil {
		return err
	}
	db, err := config.LoadDatabase(lookup)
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
	for _, s := range selected {
		result, err := s.run(ctx, pool)
		if err != nil {
			return fmt.Errorf("seed %s: %w", s.name, err)
		}
		slog.Info("seeded", "seed", s.name, "result", result)
	}
	return nil
}

func selectSeeds(names []string) ([]seed, error) {
	if len(names) == 0 {
		return seeds, nil
	}
	selected := make([]seed, 0, len(names))
	for _, name := range names {
		i := slices.IndexFunc(seeds, func(s seed) bool { return s.name == name })
		if i < 0 {
			available := make([]string, len(seeds))
			for j, s := range seeds {
				available[j] = s.name
			}
			return nil, fmt.Errorf("unknown seed %q, available: %s", name, strings.Join(available, ", "))
		}
		selected = append(selected, seeds[i])
	}
	return selected, nil
}
