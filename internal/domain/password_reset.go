package domain

import (
	"time"

	"github.com/google/uuid"
)

// PasswordResetToken is a single-use, time-limited token for the forgot-password
// flow. Only the SHA-256 hash of the raw token is stored; the raw value is sent
// to the user's email and never persisted.
type PasswordResetToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	TokenHash string
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}

// IsUsable reports whether the token is unused and unexpired.
func (t PasswordResetToken) IsUsable() bool {
	return t.UsedAt == nil && time.Now().Before(t.ExpiresAt)
}
