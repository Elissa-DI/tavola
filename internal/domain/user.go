package domain

import "github.com/google/uuid"

// UserStatus is the lifecycle state of a staff user account.
type UserStatus string

const (
	UserActive   UserStatus = "active"
	UserInvited  UserStatus = "invited"
	UserDisabled UserStatus = "disabled"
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
