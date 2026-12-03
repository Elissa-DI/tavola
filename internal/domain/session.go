package domain

import (
	"time"

	"github.com/google/uuid"
)

// Session is a server-side record backing a refresh token, enabling revocation
// (logout, password change, admin kill). The access token carries the session
// id so the auth middleware can reject revoked sessions.
type Session struct {
	ID               uuid.UUID  `json:"id"`
	UserID           uuid.UUID  `json:"user_id"`
	VenueID          uuid.UUID  `json:"venue_id"`
	RefreshTokenHash string     `json:"-"`
	UserAgent        string     `json:"user_agent"`
	IP               string     `json:"ip"`
	ExpiresAt        time.Time  `json:"expires_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

// IsActive reports whether the session is neither revoked nor expired.
func (s Session) IsActive() bool {
	return s.RevokedAt == nil && time.Now().Before(s.ExpiresAt)
}
