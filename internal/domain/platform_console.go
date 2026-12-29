package domain

import (
	"time"

	"github.com/google/uuid"
)

// RuleError is a refusal the caller can act on, such as "this is the venue's
// last active owner". Its text is safe to show as is.
type RuleError struct{ Msg string }

func (e *RuleError) Error() string { return e.Msg }

// Rule builds a RuleError.
func Rule(msg string) error { return &RuleError{Msg: msg} }

// VenuePurgeWindow is how long a deleted venue can be restored.
const VenuePurgeWindow = 30 * 24 * time.Hour

// OwnerRole is the system role that always holds every permission.
const OwnerRole = "Owner"

// PlatformUser is a venue user as the platform console sees it.
type PlatformUser struct {
	ID                 uuid.UUID  `json:"id"`
	VenueID            uuid.UUID  `json:"venue_id"`
	VenueName          string     `json:"venue_name"`
	VenueSlug          string     `json:"venue_slug"`
	VenueDeleted       bool       `json:"venue_deleted"`
	Email              string     `json:"email"`
	FirstName          string     `json:"first_name"`
	LastName           string     `json:"last_name"`
	Status             UserStatus `json:"status"`
	Roles              []string   `json:"roles"`
	MFAEnabled         bool       `json:"mfa_enabled"`
	EmailVerified      bool       `json:"email_verified"`
	MustChangePassword bool       `json:"must_change_password"`
	LockedUntil        *time.Time `json:"locked_until,omitempty"`
	LastSessionAt      *time.Time `json:"last_session_at,omitempty"`
	ActiveSessions     int        `json:"active_sessions"`
	CreatedAt          time.Time  `json:"created_at"`
	DeletedAt          *time.Time `json:"deleted_at,omitempty"`
}

// IsOwner reports whether the user holds the Owner role.
func (u PlatformUser) IsOwner() bool {
	for _, r := range u.Roles {
		if r == OwnerRole {
			return true
		}
	}
	return false
}

// PlatformUserFilter narrows the cross-venue user listing.
type PlatformUserFilter struct {
	Query       string // name, email or venue
	VenueIDs    []uuid.UUID
	Statuses    []string // active, invited, disabled, locked, deleted
	Roles       []string
	MFA         *bool
	SessionFrom *time.Time
	SessionTo   *time.Time
	CreatedFrom *time.Time
	CreatedTo   *time.Time
	Sort        string
	Desc        bool
	Limit       int
	Offset      int
}

// PlatformUserStats counts users for the console's stat cards.
type PlatformUserStats struct {
	Total     int `json:"total"`
	Active    int `json:"active"`
	Invited   int `json:"invited"`
	Suspended int `json:"suspended"`
	Locked    int `json:"locked"`
	MFA       int `json:"mfa"`
	Deleted   int `json:"deleted"`
}

// PlatformAdminView is an admin with session figures for the listing.
type PlatformAdminView struct {
	PlatformAdmin
	LastSessionAt  *time.Time `json:"last_session_at,omitempty"`
	ActiveSessions int        `json:"active_sessions"`
}

// PlatformAdminToken is a single-use set-password link (hash only).
type PlatformAdminToken struct {
	ID        uuid.UUID
	AdminID   uuid.UUID
	TokenHash string
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}

// VenueTypeDef is one admin-managed kind of venue.
type VenueTypeDef struct {
	Key       VenueType `json:"key"`
	Name      string    `json:"name"`
	Icon      string    `json:"icon"`
	Active    bool      `json:"active"`
	SortOrder int       `json:"sort_order"`
	// Venues counts the venues of this type, deleted ones included: they can
	// still be restored, so the type must outlive them.
	Venues    int       `json:"venues"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RoleTemplate is a default role copied into every new venue.
type RoleTemplate struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Permissions []string  `json:"permissions"`
	Locked      bool      `json:"locked"` // Owner: always every permission
	SortOrder   int       `json:"sort_order"`
	// Venues have a system role of this name; Differs of them do not match the
	// template's permissions.
	Venues    int       `json:"venues"`
	Differs   int       `json:"differs"`
	UpdatedAt time.Time `json:"updated_at"`

	KnownPermissions []string `json:"-"`
}

// VenueRole is a venue's role with the number of people holding it.
type VenueRole struct {
	Role
	Members int `json:"members"`
}

// PlatformSettings are the values in force: an admin's override, or the
// environment's default.
type PlatformSettings struct {
	BrandName          string `json:"brand_name"`
	BrandTagLine       string `json:"brand_tagline"`
	BrandWebsite       string `json:"brand_website"`
	SupportEmail       string `json:"support_email"`
	LockoutThreshold   int    `json:"lockout_threshold"`
	LockoutMinutes     int    `json:"lockout_minutes"`
	MaintenanceMessage string `json:"maintenance_message"`
}

// FeatureUsage counts the venues a feature reaches.
type FeatureUsage struct {
	Feature Feature `json:"feature"`
	// Entitled venues may use it; Enabled ones also have it switched on.
	Entitled int `json:"entitled"`
	Enabled  int `json:"enabled"`
}

// SyncPermissions adds permissions that joined the catalog since the last sync
// to a template that has them by default. It never re-adds one an admin removed.
func SyncPermissions(current, defaults, known []string) (next []string, changed bool) {
	seen := make(map[string]bool, len(current)+len(known))
	for _, p := range current {
		seen[p] = true
	}
	for _, p := range known {
		seen[p] = true
	}
	next = append([]string{}, current...)
	for _, p := range defaults {
		if !seen[p] {
			seen[p] = true
			next = append(next, p)
			changed = true
		}
	}
	return next, changed
}
