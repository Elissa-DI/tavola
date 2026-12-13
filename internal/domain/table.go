package domain

import (
	"time"

	"github.com/google/uuid"
)

// TableKind distinguishes the physical nature of a bookable space. A "table" is
// the generic unit; high-end venues may instead sell private rooms.
type TableKind string

const (
	TableKindTable TableKind = "table"
	TableKindRoom  TableKind = "room"
)

// ValidTableKind reports whether k is a known space kind.
func ValidTableKind(k TableKind) bool {
	return k == TableKindTable || k == TableKindRoom
}

// TableState carries both availability and service status for a space. The
// reservations module (and, later, AI camera occupancy) writes the same field,
// so a single source of truth drives "is this space free?".
type TableState string

const (
	TableAvailable     TableState = "available"      // free to seat or book
	TableBooked        TableState = "booked"         // reserved/held (see HeldUntil)
	TableSeated        TableState = "seated"         // guests present
	TableOrdering      TableState = "ordering"       // actively ordering
	TableBillRequested TableState = "bill_requested" // awaiting payment
	TableOutOfService  TableState = "out_of_service" // temporarily unusable
)

// ValidTableState reports whether s is a known state.
func ValidTableState(s TableState) bool {
	switch s {
	case TableAvailable, TableBooked, TableSeated, TableOrdering, TableBillRequested, TableOutOfService:
		return true
	default:
		return false
	}
}

// Table is a bookable space (a physical table or a private room) within a venue.
// Each carries an opaque public_code embedded in its QR so guests resolve it
// without exposing internal ids.
type Table struct {
	BaseEntity
	VenueID    uuid.UUID  `json:"venue_id"`
	Label      string     `json:"label"`
	Kind       TableKind  `json:"kind"`
	Zone       string     `json:"zone"`
	Seats      int        `json:"seats"`
	PublicCode string     `json:"public_code"`
	State      TableState `json:"state"`
	HeldUntil  *time.Time `json:"held_until,omitempty"`
	Active     bool       `json:"active"`
}
