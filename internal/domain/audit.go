package domain

import (
	"time"

	"github.com/google/uuid"
)

// Audit actor types.
const (
	ActorUser      = "user"      // a signed-in venue user
	ActorPlatform  = "platform"  // a Tavola platform admin
	ActorGuest     = "guest"     // the public QR surface
	ActorAnonymous = "anonymous" // nobody signed in (e.g. a failed sign-in)
)

// AuditLog records one mutating request for the audit trail. Actor and venue are
// pointers because some audited requests are unauthenticated. No foreign keys
// reference these ids, so the trail survives deletion of the referenced rows.
type AuditLog struct {
	ID           uuid.UUID      `json:"id"`
	VenueID      *uuid.UUID     `json:"venue_id,omitempty"`
	VenueName    string         `json:"venue_name,omitempty"`
	ActorType    string         `json:"actor_type"`
	ActorUserID  *uuid.UUID     `json:"actor_user_id,omitempty"`
	ActorAdminID *uuid.UUID     `json:"actor_admin_id,omitempty"`
	ActorEmail   string         `json:"actor_email"`
	Action       string         `json:"action"` // readable, e.g. "Cancel order"
	Method       string         `json:"method"`
	Path         string         `json:"path"` // the route pattern, never raw input
	TargetType   string         `json:"target_type"`
	TargetID     string         `json:"target_id"`
	Status       int            `json:"status"`
	RequestID    string         `json:"request_id"`
	IP           string         `json:"ip"`
	UserAgent    string         `json:"user_agent"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`

	// VenueSlug resolves VenueID on write when only the slug is known.
	VenueSlug string `json:"-"`
}

// AuditFilter narrows an audit listing. Zero values mean "no filter".
type AuditFilter struct {
	// VenueScope confines everything to one venue. The venue plane always sets it.
	VenueScope *uuid.UUID

	Query      string // actor email or target id
	VenueIDs   []uuid.UUID
	PersonID   *uuid.UUID // entries by or about this user or admin
	ActorTypes []string
	Actions    []string
	Outcomes   []string // success, failed
	From, To   *time.Time
	// Hour-of-day range ("22:00" to "02:00" wraps) in TimeZone.
	TimeFrom, TimeTo string
	TimeZone         string
	Sort             string
	Desc             bool
	Limit, Offset    int
}

// AuditStats summarises the entries matching a filter.
type AuditStats struct {
	Total         int `json:"total"`
	Failed        int `json:"failed"`
	FailedSignIns int `json:"failed_sign_ins"`
	Actors        int `json:"actors"`
}
