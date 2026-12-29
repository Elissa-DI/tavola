package domain

import (
	"time"

	"github.com/google/uuid"
)

// VenueType is the key of an admin-managed venue type (see VenueTypeDef). The
// list lives in the venue_types table, not in code.
type VenueType string

// DeploymentShape is how the venue is hosted.
type DeploymentShape string

const (
	DeploymentPooled    DeploymentShape = "pooled"    // shared multi-tenant database
	DeploymentDedicated DeploymentShape = "dedicated" // isolated database for this venue
)

// VenueStatus is the lifecycle state of a venue.
type VenueStatus string

const (
	VenueActive    VenueStatus = "active"
	VenueSuspended VenueStatus = "suspended"
	VenueClosed    VenueStatus = "closed"
)

// Module identifies a toggleable feature module. Core modules are always on and
// are intentionally excluded from the toggle set.
type Module string

const (
	ModuleLoyalty       Module = "loyalty"
	ModuleFreeAppetizer Module = "free_appetizer"
	ModuleAIAssistant   Module = "ai_assistant"
	ModuleReviews       Module = "reviews"
	ModuleStaff         Module = "staff"
	ModuleRemoteOrder   Module = "remote_order"
	ModuleReservations  Module = "reservations"
	ModuleShifts        Module = "shifts"
)

// ToggleableModules lists every module a venue may switch on or off.
var ToggleableModules = []Module{
	ModuleLoyalty, ModuleFreeAppetizer, ModuleAIAssistant,
	ModuleReviews, ModuleStaff, ModuleRemoteOrder, ModuleReservations,
	ModuleShifts,
}

// Venue is a tenant: a restaurant, bar, cafe, hotel or any other venue type.
type Venue struct {
	BaseEntity
	Name       string          `json:"name"`
	Slug       string          `json:"slug"`
	Type       VenueType       `json:"type"`
	Deployment DeploymentShape `json:"deployment"`
	Status     VenueStatus     `json:"status"`
	Modules    map[Module]bool `json:"modules"`
	PayTiming  PayTiming       `json:"pay_timing"`
	// PurgeAfter is when a deleted venue stops being restorable.
	PurgeAfter *time.Time `json:"purge_after,omitempty"`
}

// ModuleEnabled reports whether a toggleable module is on for this venue.
func (v Venue) ModuleEnabled(m Module) bool {
	return v.Modules[m]
}

// NewVenueID returns a fresh venue id.
func NewVenueID() uuid.UUID { return uuid.New() }
