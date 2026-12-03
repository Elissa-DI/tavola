package domain

import (
	"time"

	"github.com/google/uuid"
)

// PlatformAdmin is a Tavola staff operator who provisions and oversees venues.
// Platform admins sit ABOVE the tenant boundary: they belong to no venue and
// their credentials and sessions are stored separately from venue users so a
// compromise of one tier does not reach the other.
type PlatformAdmin struct {
	ID                 uuid.UUID  `json:"id"`
	Email              string     `json:"email"`
	PasswordHash       string     `json:"-"`
	Name               string     `json:"name"`
	Status             UserStatus `json:"status"`
	MustChangePassword bool       `json:"must_change_password"`
	PasswordChangedAt  *time.Time `json:"password_changed_at,omitempty"`
	FailedLoginCount   int        `json:"-"`
	LockedUntil        *time.Time `json:"locked_until,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	DeletedAt          *time.Time `json:"-"`
}

// IsLocked reports whether the admin account is under a failed-login lock.
func (a PlatformAdmin) IsLocked() bool {
	return a.LockedUntil != nil && time.Now().Before(*a.LockedUntil)
}

// PlatformSession backs a platform-admin refresh token, enabling revocation.
type PlatformSession struct {
	ID               uuid.UUID
	AdminID          uuid.UUID
	RefreshTokenHash string
	UserAgent        string
	IP               string
	ExpiresAt        time.Time
	RevokedAt        *time.Time
	CreatedAt        time.Time
}

// IsActive reports whether the platform session is neither revoked nor expired.
func (s PlatformSession) IsActive() bool {
	return s.RevokedAt == nil && time.Now().Before(s.ExpiresAt)
}
