package auth

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	passwordScheme     = "pbkdf2-sha256"
	passwordIterations = 600_000
	passwordKeyLength  = 32
)

var (
	b64         = base64.RawURLEncoding
	tokenHeader = b64.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	errToken    = errors.New("invalid token")
)

func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, passwordKeyLength)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s$%d$%s$%s", passwordScheme, passwordIterations, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

func verifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != passwordScheme {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 {
		return false
	}
	salt, saltErr := b64.DecodeString(parts[2])
	want, keyErr := b64.DecodeString(parts[3])
	if saltErr != nil || keyErr != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

type claims struct {
	Subject   string `json:"sub"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

func signToken(secret []byte, subject string, expiresAt time.Time) (string, error) {
	payload, err := json.Marshal(claims{Subject: subject, IssuedAt: time.Now().Unix(), ExpiresAt: expiresAt.Unix()})
	if err != nil {
		return "", err
	}
	unsigned := tokenHeader + "." + b64.EncodeToString(payload)
	return unsigned + "." + b64.EncodeToString(tokenSignature(secret, unsigned)), nil
}

func parseToken(secret []byte, token string, now time.Time) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != tokenHeader {
		return "", errToken
	}
	signature, err := b64.DecodeString(parts[2])
	if err != nil || !hmac.Equal(signature, tokenSignature(secret, parts[0]+"."+parts[1])) {
		return "", errToken
	}
	payload, err := b64.DecodeString(parts[1])
	if err != nil {
		return "", errToken
	}
	var c claims
	if err := json.Unmarshal(payload, &c); err != nil || c.Subject == "" || now.Unix() >= c.ExpiresAt {
		return "", errToken
	}
	return c.Subject, nil
}

func tokenSignature(secret []byte, unsigned string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(unsigned))
	return mac.Sum(nil)
}
