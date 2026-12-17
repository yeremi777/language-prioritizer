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

type User struct {
	ID        string
	Email     string
	FirstName string
	LastName  *string
	LearnerID string
}

type UserChange struct {
	FirstName *string
	LastName  httpx.Optional[string]
}

type Guard func(func(http.ResponseWriter, *http.Request, User)) http.HandlerFunc

type NewUser struct {
	Email        string
	PasswordHash string
	FirstName    string
	LastName     *string
}
