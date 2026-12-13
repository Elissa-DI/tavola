package domain

import (
	"time"

	"github.com/google/uuid"
)

// MFARecoveryCode is a one-time backup code for completing MFA when the
// authenticator is unavailable. Only the hash is stored.
type MFARecoveryCode struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	CodeHash  string
	UsedAt    *time.Time
	CreatedAt time.Time
}

// UserIdentity links a third-party sign-in provider account to a user.
type UserIdentity struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	Provider  string    `json:"provider"`
	Subject   string    `json:"-"` // provider's opaque user id; not exposed
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// EmailVerificationToken is a single-use token proving control of an email.
type EmailVerificationToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	TokenHash string
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}

// IsUsable reports whether the verification token is unused and unexpired.
func (t EmailVerificationToken) IsUsable() bool {
	return t.UsedAt == nil && time.Now().Before(t.ExpiresAt)
}
