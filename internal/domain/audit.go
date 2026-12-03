package domain

import (
	"time"

	"github.com/google/uuid"
)

// AuditLog records a sensitive action for the audit trail. Actor and venue are
// pointers because some audited requests are unauthenticated. No foreign keys
// reference these ids, so the trail survives deletion of the referenced rows.
type AuditLog struct {
	ID          uuid.UUID      `json:"id"`
	VenueID     *uuid.UUID     `json:"venue_id,omitempty"`
	ActorUserID *uuid.UUID     `json:"actor_user_id,omitempty"`
	Action      string         `json:"action"` // HTTP method or domain action
	Path        string         `json:"path"`
	Status      int            `json:"status"`
	RequestID   string         `json:"request_id"`
	IP          string         `json:"ip"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
}
