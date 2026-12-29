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

	// Staff assigned to the station (populated on list reads).
	Staff []StationStaff `json:"staff"`
}

// StationStaff is a person who works, or could work, at a station.
type StationStaff struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Roles []string  `json:"roles"`
}

// RouteDish picks the active station that prepares a dish: its own station, else
// the one most dishes of the same category use, else the venue's only station.
// It returns nil when none of those is conclusive.
func RouteDish(dish MenuItem, menu []MenuItem, stations []Station) *Station {
	active := map[uuid.UUID]*Station{}
	var last *Station
	for i := range stations {
		if stations[i].Active {
			last = &stations[i]
			active[last.ID] = last
		}
	}
	if dish.StationID != nil && active[*dish.StationID] != nil {
		return active[*dish.StationID]
	}
	votes := map[uuid.UUID]int{}
	for _, m := range menu {
		if m.CategoryID == dish.CategoryID && m.StationID != nil && active[*m.StationID] != nil {
			votes[*m.StationID]++
		}
	}
	var best *Station
	// Walk the ordered list, not the map, so a tie always goes the same way. A
	// kitchen wins ties: a cook can pass on a drink, a bar cannot cook.
	for i := range stations {
		st := &stations[i]
		n := votes[st.ID]
		if n == 0 {
			continue
		}
		if best == nil || n > votes[best.ID] ||
			(n == votes[best.ID] && st.Kind == StationKitchen && best.Kind != StationKitchen) {
			best = st
		}
	}
	if best != nil {
		return best
	}
	if len(active) == 1 {
		return last
	}
	return nil
}
