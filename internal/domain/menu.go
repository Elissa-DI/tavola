package domain

import "github.com/google/uuid"

// MenuCategory groups menu items (e.g. Starters, Cocktails).
type MenuCategory struct {
	BaseEntity
	VenueID     uuid.UUID `json:"venue_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	SortOrder   int       `json:"sort_order"`
	Active      bool      `json:"active"`
}

// MenuItem is a sellable dish or drink. Money is stored as integer minor units
// (price_cents) to avoid floating-point rounding. An item may route to a station.
type MenuItem struct {
	BaseEntity
	VenueID     uuid.UUID  `json:"venue_id"`
	CategoryID  uuid.UUID  `json:"category_id"`
	StationID   *uuid.UUID `json:"station_id,omitempty"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	PriceCents  int64      `json:"price_cents"`
	Currency    string     `json:"currency"`
	Available   bool       `json:"available"`
	DietaryTags []string   `json:"dietary_tags"`
	Allergens   []string   `json:"allergens"`
	ImageURL    string     `json:"image_url"`
	PrepMinutes int        `json:"prep_minutes"` // estimated prep time, for ticket/remote ETAs
	SortOrder   int        `json:"sort_order"`

	// Nested detail, populated for item/live-menu reads (not stored on this row).
	Variants       []MenuVariant       `json:"variants,omitempty"`
	ModifierGroups []MenuModifierGroup `json:"modifier_groups,omitempty"`
}

// MenuVariant is a priced option of an item (e.g. Small / Large). PriceCents is
// the absolute price when that variant is chosen.
type MenuVariant struct {
	ID         uuid.UUID `json:"id"`
	ItemID     uuid.UUID `json:"item_id"`
	Name       string    `json:"name"`
	PriceCents int64     `json:"price_cents"`
	SortOrder  int       `json:"sort_order"`
}

// MenuModifierGroup is a set of add-on choices on an item, with selection bounds.
type MenuModifierGroup struct {
	ID        uuid.UUID      `json:"id"`
	ItemID    uuid.UUID      `json:"item_id"`
	Name      string         `json:"name"`
	MinSelect int            `json:"min_select"`
	MaxSelect int            `json:"max_select"`
	Required  bool           `json:"required"`
	SortOrder int            `json:"sort_order"`
	Modifiers []MenuModifier `json:"modifiers,omitempty"`
}

// MenuModifier is a single add-on within a group (e.g. Extra cheese +50c).
type MenuModifier struct {
	ID         uuid.UUID `json:"id"`
	GroupID    uuid.UUID `json:"group_id"`
	Name       string    `json:"name"`
	PriceCents int64     `json:"price_cents"`
	SortOrder  int       `json:"sort_order"`
}

// MenuCategoryView is a category with its items, used for the public live menu.
type MenuCategoryView struct {
	MenuCategory
	Items []MenuItem `json:"items"`
}

// LiveMenu is the public, read-only view a guest sees after scanning a QR.
type LiveMenu struct {
	VenueID    uuid.UUID          `json:"venue_id"`
	VenueName  string             `json:"venue_name"`
	Categories []MenuCategoryView `json:"categories"`
}
