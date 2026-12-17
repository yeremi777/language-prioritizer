package auth

import (
	"errors"
	"net/http"

	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

var (
	ErrEmailTaken = errors.New("email is already registered")
	ErrNotFound   = errors.New("not found")
)

type Account struct {
	UserID    string
	Email     string
	FirstName string
	LastName  *string
	LearnerID string
}

type AccountChange struct {
	FirstName *string
	LastName  httpx.Optional[string]
}

type Guard func(func(http.ResponseWriter, *http.Request, Account)) http.HandlerFunc

type NewUser struct {
	Email        string
	PasswordHash string
	FirstName    string
	LastName     *string
}
