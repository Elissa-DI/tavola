package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Errors raised while a signed-in user re-proves who they are.
var (
	// ErrWrongPassword is a failed re-authentication. It is distinct from
	// ErrInvalidCreds (a failed sign-in) because it must not answer 401: clients
	// treat 401 as an expired token and replay the request, which would count the
	// same mistake twice.
	ErrWrongPassword = errors.New("wrong password")
	// ErrPasswordNotSet signals an account that has only ever signed in through
	// Google or Apple, so it has no password to confirm with.
	ErrPasswordNotSet = errors.New("password not set")
	// ErrLastOwner protects a venue from losing the only person who can run it.
	ErrLastOwner = errors.New("last active owner")
)

// HasUsablePassword reports whether the user has ever chosen a password.
// Invited accounts start with a random one that nobody knows.
func (u User) HasUsablePassword() bool {
	return !u.MustChangePassword || u.PasswordChangedAt != nil
}

// EmailChangeRequest is a new sign-in address waiting to be verified.
type EmailChangeRequest struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	NewEmail  string
	TokenHash string
	ExpiresAt time.Time
	CreatedAt time.Time
}
