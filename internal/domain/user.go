package domain

import (
	"time"

	"github.com/google/uuid"
)

// UserStatus is the lifecycle state of a staff user account.
type UserStatus string

const (
	UserActive   UserStatus = "active"
	UserInvited  UserStatus = "invited"
	UserDisabled UserStatus = "disabled"
	UserDeleted  UserStatus = "deleted"
)

// User is a staff member of a single venue.
type User struct {
	BaseEntity
	VenueID      uuid.UUID  `json:"venue_id"`
	Email        string     `json:"email"`
	PasswordHash string     `json:"-"` // never serialized
	FirstName    string     `json:"first_name"`
	LastName     string     `json:"last_name"`
	Status       UserStatus `json:"status"`

	// Credential lifecycle.
	MustChangePassword bool       `json:"must_change_password"`
	PasswordChangedAt  *time.Time `json:"password_changed_at,omitempty"`
	FailedLoginCount   int        `json:"-"`
	LockedUntil        *time.Time `json:"locked_until,omitempty"`
	InvitedBy          *uuid.UUID `json:"invited_by,omitempty"`

	// MFA & verification.
	MFAEnabled      bool       `json:"mfa_enabled"`
	MFASecretEnc    string     `json:"-"` // AES-GCM encrypted TOTP seed
	EmailVerified   bool       `json:"email_verified"`
	EmailVerifiedAt *time.Time `json:"email_verified_at,omitempty"`

	// Set-password reminder throttle (temporary-password accounts only).
	TempPWReminderCount int        `json:"-"`
	TempPWReminderAt    *time.Time `json:"-"`
}

// IsLocked reports whether the account is currently under a failed-login lock.
func (u User) IsLocked() bool {
	return u.LockedUntil != nil && time.Now().Before(*u.LockedUntil)
}

// Role is a named bundle of permissions, scoped to a venue.
type Role struct {
	BaseEntity
	VenueID     uuid.UUID `json:"venue_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	IsSystem    bool      `json:"is_system"`
	Permissions []string  `json:"permissions,omitempty"`
}

// Permission is a catalog entry describing a single capability.
type Permission struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}
