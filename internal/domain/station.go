package domain

import "github.com/google/uuid"

// StationKind classifies a service station for routing and display.
type StationKind string

const (
	StationKitchen StationKind = "kitchen"
	StationBar     StationKind = "bar"
	StationOther   StationKind = "other"
)

// ValidStationKind reports whether k is a known station kind.
func ValidStationKind(k StationKind) bool {
	switch k {
	case StationKitchen, StationBar, StationOther:
		return true
	default:
		return false
	}
}

// Station is a service point within a venue that menu items route to. In later
// phases an order fans out into per-station tickets.
type Station struct {
	BaseEntity
	VenueID   uuid.UUID   `json:"venue_id"`
	Name      string      `json:"name"`
	Kind      StationKind `json:"kind"`
	SortOrder int         `json:"sort_order"`
	Active    bool        `json:"active"`
}
