package domain

import (
	"strings"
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

// OrderCode is the short code people use to talk about an order, e.g. "#1F3A9C02".
func OrderCode(id uuid.UUID) string { return "#" + strings.ToUpper(id.String()[:8]) }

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

	// Source says who placed it: staff, or the guest from the table's QR page.
	Source OrderSource `json:"source"`
	// DrinksTiming is the answer to "drinks now, or with the food?". It sets the
	// serve timing of the order's bar tickets.
	DrinksTiming ServeTiming `json:"drinks_timing"`
	// PublicToken opens the guest's tracking page. Never sent to staff clients.
	PublicToken string `json:"-"`
	// ClientKey is chosen by the client so that a retried request returns the
	// first order instead of placing a second one.
	ClientKey string `json:"-"`

	// PayFirst keeps the order away from the stations until it is paid.
	PayFirst bool `json:"pay_first"`
	// ReleasedAt is when a pay-first order went to the stations.
	ReleasedAt *time.Time `json:"released_at,omitempty"`

	// Populated on reads.
	TableLabel    string      `json:"table_label,omitempty"`
	CreatedByName string      `json:"created_by_name,omitempty"`
	Bill          *OrderBill  `json:"bill,omitempty"`
	StationNames  []string    `json:"station_names,omitempty"`
	Items         []OrderItem `json:"items,omitempty"`
	Tickets       []Ticket    `json:"tickets,omitempty"`
}

// AwaitingPayment reports whether the stations must not see the order yet.
func (o Order) AwaitingPayment() bool {
	return o.PayFirst && o.ReleasedAt == nil && !o.Status.IsTerminal()
}

// OrderBill is the order's invoice in short, for people who follow the order.
type OrderBill struct {
	ID     uuid.UUID     `json:"id"`
	Number string        `json:"number"`
	Status InvoiceStatus `json:"status"`
}

// Settled reports whether nothing is left to pay. A refunded bill counts: the
// money was given back on purpose.
func (b *OrderBill) Settled() bool {
	return b != nil && (b.Status == InvoicePaid || b.Status == InvoiceRefunded)
}

// OrderSource is who placed an order.
type OrderSource string

const (
	SourceStaff OrderSource = "staff"
	SourceGuest OrderSource = "guest"
)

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
	// AssignedAt is when the current waiter was given the ticket.
	AssignedAt *time.Time `json:"assigned_at,omitempty"`
	// WaitingNotifiedAt is set once managers were told nobody is on shift to
	// deliver this ticket, so they are told only once.
	WaitingNotifiedAt *time.Time `json:"-"`
	// AutoServed is true when the scheduler closed the ticket because nobody
	// tapped "served".
	AutoServed bool `json:"auto_served"`

	// Populated on reads, so boards need no lookups of their own.
	StationName        string      `json:"station_name,omitempty"`
	StationKind        StationKind `json:"station_kind,omitempty"`
	AssignedWaiterName string      `json:"assigned_waiter_name,omitempty"`
	OrderType          OrderType   `json:"order_type,omitempty"`
	OrderSource        OrderSource `json:"order_source,omitempty"`
	OrderNotes         string      `json:"order_notes,omitempty"`
	GuestName          string      `json:"guest_name,omitempty"`
	TableLabel         string      `json:"table_label,omitempty"`
	PlacedAt           time.Time   `json:"placed_at"`
	CreatedBy          *uuid.UUID  `json:"created_by,omitempty"`
	CreatedByName      string      `json:"created_by_name,omitempty"`
	Items              []OrderItem `json:"items,omitempty"`
}

// Held reports whether a ticket is ready but intentionally not yet dispatched,
// waiting for the rest of its order to be ready.
func (t Ticket) Held() bool {
	return t.Status == TicketReady && t.ServeTiming == ServeWithOrder && t.AssignedWaiterID == nil
}

// Undelivered reports whether a ticket still has to reach the guest.
func (t Ticket) Undelivered() bool {
	return t.Status == TicketQueued || t.Status == TicketPreparing || t.Status == TicketReady
}

// DeriveOrderStatus computes an order's status from its tickets. Cancelled
// tickets do not count; an order whose tickets are all cancelled is cancelled.
func DeriveOrderStatus(tickets []Ticket) OrderStatus {
	var active, ready, served, started int
	for _, t := range tickets {
		switch t.Status {
		case TicketCancelled:
			continue
		case TicketPreparing:
			started++
		case TicketReady:
			ready++
		case TicketServed:
			served++
		}
		active++
	}
	switch {
	case active == 0:
		return OrderCancelled
	case served == active:
		return OrderServed
	case ready+served == active:
		return OrderReady
	case started+ready+served > 0:
		return OrderInProgress
	default:
		return OrderOpen
	}
}

// BillableCents is what the guest pays: every line except those of cancelled tickets.
func BillableCents(tickets []Ticket) int64 {
	var total int64
	for _, t := range tickets {
		if t.Status == TicketCancelled {
			continue
		}
		for _, it := range t.Items {
			total += it.LineTotalCents
		}
	}
	return total
}

// AwaitingWaiter returns the indexes of the tickets that should have a waiter
// but do not: ready ones, except those held for the rest of the order while
// something is still being prepared.
func AwaitingWaiter(tickets []Ticket) []int {
	cooking := false
	for _, t := range tickets {
		if t.Status == TicketQueued || t.Status == TicketPreparing {
			cooking = true
		}
	}
	var out []int
	for i, t := range tickets {
		if t.Status != TicketReady || t.AssignedWaiterID != nil {
			continue
		}
		if t.ServeTiming == ServeWithOrder && cooking {
			continue
		}
		out = append(out, i)
	}
	return out
}

// ServeTimingFor applies the order's drinks choice to one ticket: only bar
// tickets wait for the food, everything else goes out as soon as it is ready.
func ServeTimingFor(kind StationKind, drinks ServeTiming) ServeTiming {
	if kind == StationBar && drinks == ServeWithOrder {
		return ServeWithOrder
	}
	return ServeImmediate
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
	WaiterName     string           `json:"waiter_name,omitempty"`
	Note           string           `json:"note,omitempty"`
	Status         WaiterCallStatus `json:"status"`
	CreatedAt      time.Time        `json:"created_at"`
	AcknowledgedAt *time.Time       `json:"acknowledged_at,omitempty"`
	ResolvedAt     *time.Time       `json:"resolved_at,omitempty"`
}
