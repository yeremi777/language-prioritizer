package auth

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestPasswordHash(t *testing.T) {
	first, err := hashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	second, err := hashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, "pbkdf2-sha256$600000$") || first == second || strings.Contains(first, "correct horse") {
		t.Fatalf("hashes = %q, %q", first, second)
	}
	if !verifyPassword(first, "correct horse") {
		t.Fatal("matching password was rejected")
	}
	for _, tc := range []struct{ name, encoded, password string }{
		{"wrong password", first, "correct horsE"},
		{"malformed", "pbkdf2-sha256$600000$bad", "correct horse"},
		{"unknown scheme", strings.Replace(first, "pbkdf2-sha256", "md5", 1), "correct horse"},
		{"zero iterations", strings.Replace(first, "$600000$", "$0$", 1), "correct horse"},
	} {
		if verifyPassword(tc.encoded, tc.password) {
			t.Errorf("%s was accepted", tc.name)
		}
	}
}

func TestToken(t *testing.T) {
	secret := []byte(strings.Repeat("k", 32))
	now := time.Unix(1_800_000_000, 0)
	token, err := signToken(secret, "user-1", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if subject, err := parseToken(secret, token, now); err != nil || subject != "user-1" {
		t.Fatalf("subject = %q, error = %v", subject, err)
	}
	parts := strings.Split(token, ".")
	noneHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	forgedClaims := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-2","exp":1900000000}`))
	for _, tc := range []struct {
		name, token string
		secret      []byte
		now         time.Time
	}{
		{"expired", token, secret, now.Add(time.Hour)},
		{"wrong secret", token, []byte(strings.Repeat("x", 32)), now},
		{"forged claims", parts[0] + "." + forgedClaims + "." + parts[2], secret, now},
		{"alg none", noneHeader + "." + parts[1] + ".", secret, now},
		{"alg none with signature", noneHeader + "." + parts[1] + "." + parts[2], secret, now},
		{"garbage", "not-a-token", secret, now},
	} {
		if subject, err := parseToken(tc.secret, tc.token, tc.now); err == nil {
			t.Errorf("%s was accepted as %q", tc.name, subject)
		}
	}
}
