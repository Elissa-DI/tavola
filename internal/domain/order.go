package domain

import (
	"time"

	"github.com/google/uuid"
)

// OrderType is how an order was placed.
type OrderType string

const (
	OrderDineIn   OrderType = "dine_in"  // at a table/room in the venue
	OrderTakeaway OrderType = "takeaway" // collected in person, no table
	OrderRemote   OrderType = "remote"   // placed ahead of arrival, carries an ETA
)

// ValidOrderType reports whether t is a known order type.
func ValidOrderType(t OrderType) bool {
	return t == OrderDineIn || t == OrderTakeaway || t == OrderRemote
}

// OrderStatus is the lifecycle of an order. It is derived from its tickets
// (open → in_progress once any station starts, → ready when all are ready,
// → served when all delivered) with completed/cancelled as terminal states.
type OrderStatus string

const (
	OrderOpen       OrderStatus = "open"
	OrderInProgress OrderStatus = "in_progress"
	OrderReady      OrderStatus = "ready"
	OrderServed     OrderStatus = "served"
	OrderCompleted  OrderStatus = "completed"
	OrderCancelled  OrderStatus = "cancelled"
)

// IsTerminal reports whether the order can no longer change.
func (s OrderStatus) IsTerminal() bool {
	return s == OrderCompleted || s == OrderCancelled
}

// Order is a single request for food/drink within a venue.
type Order struct {
	BaseEntity
	VenueID       uuid.UUID   `json:"venue_id"`
	TableID       *uuid.UUID  `json:"table_id,omitempty"`
	Type          OrderType   `json:"type"`
	Status        OrderStatus `json:"status"`
	GuestName     string      `json:"guest_name,omitempty"`
	GuestPhone    string      `json:"guest_phone,omitempty"`
	Notes         string      `json:"notes,omitempty"`
	SubtotalCents int64       `json:"subtotal_cents"`
	Currency      string      `json:"currency"`
	CreatedBy     *uuid.UUID  `json:"created_by,omitempty"`
	ETAAt         *time.Time  `json:"eta_at,omitempty"`
	PlacedAt      time.Time   `json:"placed_at"`
	ReadyAt       *time.Time  `json:"ready_at,omitempty"`
	ServedAt      *time.Time  `json:"served_at,omitempty"`
	CompletedAt   *time.Time  `json:"completed_at,omitempty"`
	CancelledAt   *time.Time  `json:"cancelled_at,omitempty"`
	CancelReason  string      `json:"cancel_reason,omitempty"`

	// Populated on reads.
	Items   []OrderItem `json:"items,omitempty"`
	Tickets []Ticket    `json:"tickets,omitempty"`
}

// OrderItem is one line of an order, with all menu facts snapshotted at order
// time so later menu edits never rewrite history.
type OrderItem struct {
	ID             uuid.UUID           `json:"id"`
	OrderID        uuid.UUID           `json:"order_id"`
	TicketID       *uuid.UUID          `json:"ticket_id,omitempty"`
	VenueID        uuid.UUID           `json:"venue_id"`
	MenuItemID     *uuid.UUID          `json:"menu_item_id,omitempty"`
	VariantID      *uuid.UUID          `json:"variant_id,omitempty"`
	StationID      *uuid.UUID          `json:"station_id,omitempty"`
	NameSnapshot   string              `json:"name"`
	VariantName    string              `json:"variant_name,omitempty"`
	UnitPriceCents int64               `json:"unit_price_cents"`
	Quantity       int                 `json:"quantity"`
	LineTotalCents int64               `json:"line_total_cents"`
	Notes          string              `json:"notes,omitempty"`
	Modifiers      []OrderItemModifier `json:"modifiers,omitempty"`
	CreatedAt      time.Time           `json:"created_at"`
}

// OrderItemModifier is a snapshotted add-on chosen on a line item.
type OrderItemModifier struct {
	ModifierID uuid.UUID `json:"modifier_id"`
	Name       string    `json:"name"`
	PriceCents int64     `json:"price_cents"`
}

// TicketStatus is the lifecycle of a station ticket.
type TicketStatus string

const (
	TicketQueued    TicketStatus = "queued"
	TicketPreparing TicketStatus = "preparing"
	TicketReady     TicketStatus = "ready"
	TicketServed    TicketStatus = "served"
	TicketCancelled TicketStatus = "cancelled"
)

// ValidTicketStatus reports whether s is a known ticket status.
func ValidTicketStatus(s TicketStatus) bool {
	switch s {
	case TicketQueued, TicketPreparing, TicketReady, TicketServed, TicketCancelled:
		return true
	default:
		return false
	}
}

// CanTransitionTicket reports whether a ticket may move from->to. Forward-only
// through the prep stages; any non-terminal state may be cancelled.
func CanTransitionTicket(from, to TicketStatus) bool {
	if to == TicketCancelled {
		return from != TicketServed && from != TicketCancelled
	}
	switch from {
	case TicketQueued:
		return to == TicketPreparing || to == TicketReady
	case TicketPreparing:
		return to == TicketReady
	case TicketReady:
		return to == TicketServed
	default:
		return false
	}
}

// ServeTiming decides when a ready ticket goes out. immediate = deliver as soon
// as ready; with_order = hold until the whole order is ready, then go together
// (e.g. drinks waiting for the food).
type ServeTiming string

const (
	ServeImmediate ServeTiming = "immediate"
	ServeWithOrder ServeTiming = "with_order"
)

// ValidServeTiming reports whether t is a known serve timing.
func ValidServeTiming(t ServeTiming) bool {
	return t == ServeImmediate || t == ServeWithOrder
}

// Ticket is the slice of an order routed to one station.
type Ticket struct {
	BaseEntity
	VenueID          uuid.UUID    `json:"venue_id"`
	OrderID          uuid.UUID    `json:"order_id"`
	StationID        *uuid.UUID   `json:"station_id,omitempty"`
	Status           TicketStatus `json:"status"`
	ServeTiming      ServeTiming  `json:"serve_timing"`
	AssignedWaiterID *uuid.UUID   `json:"assigned_waiter_id,omitempty"`
	EstPrepMinutes   int          `json:"est_prep_minutes"`
	QueuedAt         time.Time    `json:"queued_at"`
	PreparingAt      *time.Time   `json:"preparing_at,omitempty"`
	ReadyAt          *time.Time   `json:"ready_at,omitempty"`
	ServedAt         *time.Time   `json:"served_at,omitempty"`
	CancelledAt      *time.Time   `json:"cancelled_at,omitempty"`

	// Populated on reads.
	Items []OrderItem `json:"items,omitempty"`
}

// Held reports whether a ticket is ready but intentionally not yet dispatched,
// waiting for the rest of its order to be ready.
func (t Ticket) Held() bool {
	return t.Status == TicketReady && t.ServeTiming == ServeWithOrder && t.AssignedWaiterID == nil
}

// WaiterCallStatus is the lifecycle of a guest's call for a waiter.
type WaiterCallStatus string

const (
	CallPending      WaiterCallStatus = "pending"
	CallAcknowledged WaiterCallStatus = "acknowledged"
	CallResolved     WaiterCallStatus = "resolved"
)

// WaiterCall is a guest's request for a waiter, raised from a table's QR. The
// distribution engine alerts an available waiter and records which table.
type WaiterCall struct {
	ID             uuid.UUID        `json:"id"`
	VenueID        uuid.UUID        `json:"venue_id"`
	TableID        *uuid.UUID       `json:"table_id,omitempty"`
	TableLabel     string           `json:"table_label"`
	WaiterID       *uuid.UUID       `json:"waiter_id,omitempty"`
	Note           string           `json:"note,omitempty"`
	Status         WaiterCallStatus `json:"status"`
	CreatedAt      time.Time        `json:"created_at"`
	AcknowledgedAt *time.Time       `json:"acknowledged_at,omitempty"`
	ResolvedAt     *time.Time       `json:"resolved_at,omitempty"`
}
