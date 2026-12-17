//go:build integration

package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yeremi777/language-prioritizer/internal/database/dbtest"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

func TestRepository(t *testing.T) {
	pool := dbtest.Migrated(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	expires := time.Now().Add(time.Hour)
	first, second := []byte("first-session-digest"), []byte("second-session-digest")

	userID, err := repo.Register(ctx, NewUser{Email: "owner@example.com", PasswordHash: "hash", FirstName: "Owner"}, first, expires)
	if err != nil {
		t.Fatal(err)
	}
	account, err := repo.Account(ctx, userID, first)
	if err != nil || account.UserID != userID || account.Email != "owner@example.com" || account.FirstName != "Owner" || account.LastName != nil || account.LearnerID == "" {
		t.Fatalf("account = %+v, error = %v", account, err)
	}
	var timeZone string
	var languages int
	if err := pool.QueryRow(ctx, "SELECT time_zone, (SELECT COUNT(*) FROM learner_languages WHERE learner_id = $1) FROM learners WHERE id = $1", account.LearnerID).Scan(&timeZone, &languages); err != nil || timeZone != "UTC" || languages != 0 {
		t.Fatalf("learner time zone = %q, languages = %d, error = %v", timeZone, languages, err)
	}

	if _, err := repo.Register(ctx, NewUser{Email: "owner@example.com", PasswordHash: "hash", FirstName: "Owner"}, []byte("duplicate-digest"), expires); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate register error = %v", err)
	}
	var users, learners, sessions int
	if err := pool.QueryRow(ctx, "SELECT (SELECT COUNT(*) FROM users), (SELECT COUNT(*) FROM learners), (SELECT COUNT(*) FROM user_sessions)").Scan(&users, &learners, &sessions); err != nil || users != 1 || learners != 1 || sessions != 1 {
		t.Fatalf("users=%d learners=%d sessions=%d error=%v", users, learners, sessions, err)
	}

	var before time.Time
	if err := pool.QueryRow(ctx, "SELECT updated_at FROM users WHERE id = $1", userID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateAccount(ctx, userID, AccountChange{FirstName: new("Jack"), LastName: httpx.Optional[string]{Set: true, Value: new("Smith")}}); err != nil {
		t.Fatal(err)
	}
	if account, err = repo.Account(ctx, userID, first); err != nil || account.FirstName != "Jack" || account.LastName == nil || *account.LastName != "Smith" {
		t.Fatalf("renamed account = %+v, error = %v", account, err)
	}
	if err := repo.UpdateAccount(ctx, userID, AccountChange{LastName: httpx.Optional[string]{Set: true}}); err != nil {
		t.Fatal(err)
	}
	var after time.Time
	if err := pool.QueryRow(ctx, "SELECT updated_at FROM users WHERE id = $1", userID).Scan(&after); err != nil || !after.After(before) {
		t.Fatalf("updated_at before=%v after=%v error=%v", before, after, err)
	}
	if account, err = repo.Account(ctx, userID, first); err != nil || account.FirstName != "Jack" || account.LastName != nil {
		t.Fatalf("cleared last name account = %+v, error = %v", account, err)
	}

	credentialUser, hash, err := repo.Credentials(ctx, "owner@example.com")
	if err != nil || credentialUser != userID || hash != "hash" {
		t.Fatalf("credentials = %q %q, error = %v", credentialUser, hash, err)
	}
	if _, _, err := repo.Credentials(ctx, "nobody@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown credentials error = %v", err)
	}

	if err := repo.CreateSession(ctx, userID, second, expires); err != nil {
		t.Fatal(err)
	}
	if err := repo.RevokeSession(ctx, userID, first); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Account(ctx, userID, first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked session error = %v", err)
	}
	if _, err := repo.Account(ctx, userID, second); err != nil {
		t.Fatalf("other session after logout: %v", err)
	}

	otherID, err := repo.Register(ctx, NewUser{Email: "other@example.com", PasswordHash: "hash", FirstName: "Other", LastName: new("Person")}, []byte("other-digest"), expires)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Account(ctx, otherID, second); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session of another user error = %v", err)
	}
	expired := []byte("expired-digest")
	if err := repo.CreateSession(ctx, userID, expired, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Account(ctx, userID, expired); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session error = %v", err)
	}
}
