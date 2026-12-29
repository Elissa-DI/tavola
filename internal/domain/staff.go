package domain

import (
	"time"

	"github.com/google/uuid"
)

// OwnerRoleName is the seeded role with full access. A venue always keeps at
// least one active person on it.
const OwnerRoleName = "Owner"

// IsOwner reports whether the role is the venue's seeded Owner role.
func (r Role) IsOwner() bool { return r.IsSystem && r.Name == OwnerRoleName }

// StaffRole is a role as shown next to a person.
type StaffRole struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	IsSystem bool      `json:"is_system"`
}

// StaffProfile is a staff member with what a manager needs to see about them.
type StaffProfile struct {
	User
	Roles []StaffRole `json:"roles"`
	// OnShift is the switch that lets orders and calls reach them.
	OnShift bool `json:"on_shift"`
	// LastSignInAt is their most recent sign-in, nil if they never signed in.
	LastSignInAt *time.Time `json:"last_sign_in_at,omitempty"`
}

// IsOwner reports whether the person holds the Owner role.
func (p StaffProfile) IsOwner() bool {
	for _, r := range p.Roles {
		if r.IsSystem && r.Name == OwnerRoleName {
			return true
		}
	}
	return false
}

// StaffActivity is one change a person made, taken from the audit trail.
type StaffActivity struct {
	Action    string    `json:"action"`
	Path      string    `json:"path"`
	Status    int       `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}
