package database

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

type rows struct {
	values []struct {
		version int64
		applied bool
	}
	index int
}

func (r *rows) Next() bool { r.index++; return r.index <= len(r.values) }
func (r *rows) Scan(dest ...any) error {
	v := dest[0].(*int64)
	a := dest[1].(*bool)
	*v = r.values[r.index-1].version
	*a = r.values[r.index-1].applied
	return nil
}
func (r *rows) Err() error { return nil }
func (r *rows) Close()     {}

type fakeQuery struct {
	r   *rows
	err error
}

func (f fakeQuery) Query(context.Context, string, ...any) (Rows, error) { return f.r, f.err }
func TestCheckMigrations(t *testing.T) {
	for _, tc := range []struct {
		name string
		r    *rows
		err  error
		want string
	}{
		{"fresh", nil, &pgconn.PgError{Code: "42P01"}, "Run make migrate-up"},
		{"query failure", nil, errors.New("connection lost"), "schema compatibility check failed"},
		{"pending", &rows{}, nil, "Run make migrate-up"},
		{"applied", &rows{values: []struct {
			version int64
			applied bool
		}{{20261217073321, true}, {20261221043646, true}, {20261221044011, true}}}, nil, ""},
		{"missing intermediate", &rows{values: []struct {
			version int64
			applied bool
		}{{20261217073321, true}}}, nil, "Run make migrate-up"},
		{"reverted", &rows{values: []struct {
			version int64
			applied bool
		}{{20261217073321, true}, {20261217073321, false}}}, nil, "Run make migrate-up"},
		{"ahead", &rows{values: []struct {
			version int64
			applied bool
		}{{20261217073321, true}, {20261218000000, true}}}, nil, "matching binary"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckMigrations(context.Background(), fakeQuery{tc.r, tc.err})
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}
