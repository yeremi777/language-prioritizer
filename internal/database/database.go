package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const learnerSchemaVersion int64 = 20261217073321
const confirmedZoneVersion int64 = 20261221043646
const plannerRecordsVersion int64 = 20261221044011

type Rows interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close()
}
type Querier interface {
	Query(context.Context, string, ...any) (Rows, error)
}

type poolQuery struct{ pool *pgxpool.Pool }

func (p poolQuery) Query(ctx context.Context, sql string, args ...any) (Rows, error) {
	return p.pool.Query(ctx, sql, args...)
}

func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, errors.New("database connection failed")
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, errors.New("database connection failed")
	}
	return pool, nil
}

func CheckPoolMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	return CheckMigrations(ctx, poolQuery{pool})
}

func CheckMigrations(ctx context.Context, q Querier) error {
	rows, err := q.Query(ctx, "SELECT version_id, is_applied FROM goose_db_version ORDER BY id")
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
			return errors.New("database migrations are pending. Run make migrate-up")
		}
		return errors.New("schema compatibility check failed")
	}
	defer rows.Close()
	state := map[int64]bool{}
	for rows.Next() {
		var version int64
		var applied bool
		if err := rows.Scan(&version, &applied); err != nil {
			return errors.New("schema compatibility check failed")
		}
		if version != 0 && version != learnerSchemaVersion && version != confirmedZoneVersion && version != plannerRecordsVersion {
			return fmt.Errorf("schema compatibility error: use the matching binary and migrations")
		}
		state[version] = applied
	}
	if rows.Err() != nil {
		return errors.New("schema compatibility check failed")
	}
	if !state[learnerSchemaVersion] || !state[confirmedZoneVersion] || !state[plannerRecordsVersion] {
		return errors.New("database migrations are pending. Run make migrate-up")
	}
	return nil
}
