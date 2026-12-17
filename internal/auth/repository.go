package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) Repository { return Repository{pool: pool} }

func (r Repository) Register(ctx context.Context, user NewUser, tokenHash []byte, expiresAt time.Time) (string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var userID string
	err = tx.QueryRow(ctx, "INSERT INTO users (email, password_hash, first_name, last_name) VALUES ($1, $2, $3, $4) RETURNING id", user.Email, user.PasswordHash, user.FirstName, user.LastName).Scan(&userID)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
		return "", ErrEmailTaken
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO learners (user_id, time_zone) VALUES ($1, 'UTC')", userID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO user_sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3)", userID, tokenHash, expiresAt); err != nil {
		return "", err
	}
	return userID, tx.Commit(ctx)
}

func (r Repository) Credentials(ctx context.Context, email string) (string, string, error) {
	var userID, passwordHash string
	err := r.pool.QueryRow(ctx, "SELECT id, password_hash FROM users WHERE email = $1", email).Scan(&userID, &passwordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotFound
	}
	return userID, passwordHash, err
}

func (r Repository) CreateSession(ctx context.Context, userID string, tokenHash []byte, expiresAt time.Time) error {
	_, err := r.pool.Exec(ctx, "INSERT INTO user_sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3)", userID, tokenHash, expiresAt)
	return err
}

func (r Repository) Account(ctx context.Context, userID string, tokenHash []byte) (Account, error) {
	var a Account
	err := r.pool.QueryRow(ctx, `SELECT u.id, u.email, u.first_name, u.last_name, l.id FROM user_sessions s
		JOIN users u ON u.id = s.user_id
		JOIN learners l ON l.user_id = u.id
		WHERE s.token_hash = $1 AND s.user_id = $2 AND s.revoked_at IS NULL AND s.expires_at > now()`, tokenHash, userID).Scan(&a.UserID, &a.Email, &a.FirstName, &a.LastName, &a.LearnerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	return a, err
}

func (r Repository) RevokeSession(ctx context.Context, userID string, tokenHash []byte) error {
	_, err := r.pool.Exec(ctx, "UPDATE user_sessions SET revoked_at = now() WHERE token_hash = $1 AND user_id = $2 AND revoked_at IS NULL", tokenHash, userID)
	return err
}

func (r Repository) UpdateAccount(ctx context.Context, userID string, change AccountChange) error {
	_, err := r.pool.Exec(ctx, `UPDATE users SET first_name = COALESCE($2, first_name),
		last_name = CASE WHEN $3 THEN $4 ELSE last_name END, updated_at = now() WHERE id = $1`, userID, change.FirstName, change.LastName.Set, change.LastName.Value)
	return err
}
