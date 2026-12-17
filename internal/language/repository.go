package language

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) Repository { return Repository{pool: pool} }
func (r Repository) List(ctx context.Context) ([]Language, error) {
	rows, err := r.pool.Query(ctx, "SELECT code, name, variant FROM languages ORDER BY code")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Language
	for rows.Next() {
		var item Language
		if err := rows.Scan(&item.Code, &item.Name, &item.Variant); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r Repository) Seed(ctx context.Context) (int64, error) {
	codes, names, variants := make([]string, len(catalogue)), make([]string, len(catalogue)), make([]string, len(catalogue))
	for i, l := range catalogue {
		codes[i], names[i], variants[i] = l.Code, l.Name, l.Variant
	}
	tag, err := r.pool.Exec(ctx, "INSERT INTO languages (code, name, variant) SELECT * FROM unnest($1::text[], $2::text[], $3::text[]) ON CONFLICT (code) DO NOTHING", codes, names, variants)
	return tag.RowsAffected(), err
}
