package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// OrderService is the orders engine: it places orders (snapshotting menu facts),
// fans each order out into per-station tickets, drives the ticket state machine,
// dispatches ready tickets to available waiters, and keeps order status and the
// dine-in table state in step.
type OrderService struct {
	orders   repository.OrderRepository
	menu     repository.MenuRepository
	tables   repository.TableRepository
	waiters  repository.WaiterRepository
	calls    repository.WaiterCallRepository
	notifier notification.Notifier
	tx       repository.Tx
}

// NewOrderService constructs an OrderService.
func NewOrderService(
	orders repository.OrderRepository,
	menu repository.MenuRepository,
	tables repository.TableRepository,
	waiters repository.WaiterRepository,
	calls repository.WaiterCallRepository,
	notifier notification.Notifier,
	tx repository.Tx,
) *OrderService {
	return &OrderService{orders: orders, menu: menu, tables: tables, waiters: waiters, calls: calls, notifier: notifier, tx: tx}
}

// dispatchNote pairs an alerted waiter with the ticket, for post-commit notify.
type dispatchNote struct {
	waiterID uuid.UUID
	ticket   domain.Ticket
}

// OrderLineInput is one requested line of a new order.
type OrderLineInput struct {
	MenuItemID  uuid.UUID
	VariantID   *uuid.UUID
	Quantity    int
	Notes       string
	ModifierIDs []uuid.UUID
}

// CreateOrderInput is a request to place an order.
type CreateOrderInput struct {
	Type       domain.OrderType
	TableID    *uuid.UUID
	GuestName  string
	GuestPhone string
	Notes      string
	Lines      []OrderLineInput
	CreatedBy  *uuid.UUID
}

// Create places an order: it validates and snapshots each line against the live
// menu, computes totals, fans the lines out into one ticket per station, and
// (for dine-in) marks the table as ordering — all atomically.
func (s *OrderService) Create(ctx context.Context, venueID uuid.UUID, in CreateOrderInput) (*domain.Order, error) {
	if !domain.ValidOrderType(in.Type) {
		return nil, fmt.Errorf("%w: invalid order type %q", domain.ErrInvalidInput, in.Type)
	}
	if len(in.Lines) == 0 {
		return nil, fmt.Errorf("%w: an order needs at least one item", domain.ErrInvalidInput)
	}

	// Dine-in requires a real, active table in this venue.
	var table *domain.Table
	if in.Type == domain.OrderDineIn {
		if in.TableID == nil {
			return nil, fmt.Errorf("%w: dine-in orders require a table", domain.ErrInvalidInput)
		}
		t, err := s.tables.GetByID(ctx, venueID, *in.TableID)
		if err != nil {
			return nil, fmt.Errorf("%w: table not found in this venue", domain.ErrInvalidInput)
		}
		table = t
	} else {
		in.TableID = nil // non-dine-in orders never carry a table
	}

	now := time.Now().UTC()
	orderID := uuid.New()
	order := &domain.Order{
		BaseEntity: domain.BaseEntity{ID: orderID, CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, TableID: in.TableID, Type: in.Type, Status: domain.OrderOpen,
		GuestName: strings.TrimSpace(in.GuestName), GuestPhone: strings.TrimSpace(in.GuestPhone),
		Notes: strings.TrimSpace(in.Notes), Currency: "USD", CreatedBy: in.CreatedBy, PlacedAt: now,
	}

	// Build snapshotted line items grouped by station.
	type stationGroup struct {
		stationID *uuid.UUID
		items     []*domain.OrderItem
		maxPrep   int
	}
	groups := map[string]*stationGroup{}
	var subtotal int64
	for _, line := range in.Lines {
		oi, prep, err := s.snapshotLine(ctx, venueID, orderID, line)
		if err != nil {
			return nil, err
		}
		subtotal += oi.LineTotalCents
		key := "none"
		if oi.StationID != nil {
			key = oi.StationID.String()
		}
		g := groups[key]
		if g == nil {
			g = &stationGroup{stationID: oi.StationID}
			groups[key] = g
		}
		g.items = append(g.items, oi)
		if prep > g.maxPrep {
			g.maxPrep = prep
		}
	}
	order.SubtotalCents = subtotal

	// One ticket per station group; order ETA (remote) is the longest prep.
	maxPrep := 0
	var tickets []*domain.Ticket
	for _, g := range groups {
		tid := uuid.New()
		tk := &domain.Ticket{
			BaseEntity: domain.BaseEntity{ID: tid, CreatedAt: now, UpdatedAt: now},
			VenueID:    venueID, OrderID: orderID, StationID: g.stationID,
			Status: domain.TicketQueued, ServeTiming: domain.ServeImmediate,
			EstPrepMinutes: g.maxPrep, QueuedAt: now,
		}
		for _, oi := range g.items {
			oi.TicketID = &tid
		}
		tickets = append(tickets, tk)
		if g.maxPrep > maxPrep {
			maxPrep = g.maxPrep
		}
	}
	if in.Type == domain.OrderRemote && maxPrep > 0 {
		eta := now.Add(time.Duration(maxPrep) * time.Minute)
		order.ETAAt = &eta
	}

	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.orders.CreateOrder(ctx, order); err != nil {
			return err
		}
		for _, tk := range tickets {
			if err := s.orders.CreateTicket(ctx, tk); err != nil {
				return err
			}
		}
		for _, g := range groups {
			for _, oi := range g.items {
				if err := s.orders.CreateOrderItem(ctx, oi); err != nil {
					return err
				}
			}
		}
		// Dine-in: mark the table as ordering so the floor reflects the sitting.
		if table != nil && (table.State == domain.TableAvailable || table.State == domain.TableBooked) {
			if err := s.tables.SetState(ctx, venueID, table.ID, domain.TableOrdering, nil); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, venueID, orderID)
}

// snapshotLine validates one requested line against the live menu and returns a
// fully snapshotted order item plus its item's prep minutes.
func (s *OrderService) snapshotLine(ctx context.Context, venueID, orderID uuid.UUID, line OrderLineInput) (*domain.OrderItem, int, error) {
	if line.Quantity <= 0 {
		return nil, 0, fmt.Errorf("%w: quantity must be at least 1", domain.ErrInvalidInput)
	}
	item, err := s.menu.GetItem(ctx, venueID, line.MenuItemID)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: menu item not found", domain.ErrInvalidInput)
	}
	if !item.Available {
		return nil, 0, fmt.Errorf("%w: %q is not available", domain.ErrInvalidInput, item.Name)
	}

	unit := item.PriceCents
	variantName := ""
	var variantID *uuid.UUID
	if line.VariantID != nil {
		variants, err := s.menu.ListVariants(ctx, item.ID)
		if err != nil {
			return nil, 0, err
		}
		matched := false
		for _, v := range variants {
			if v.ID == *line.VariantID {
				unit, variantName, variantID, matched = v.PriceCents, v.Name, &v.ID, true
				break
			}
		}
		if !matched {
			return nil, 0, fmt.Errorf("%w: variant does not belong to item %q", domain.ErrInvalidInput, item.Name)
		}
	}

	// Validate + snapshot modifiers against the item's groups, enforcing bounds.
	mods, modsTotal, err := s.snapshotModifiers(ctx, item, line.ModifierIDs)
	if err != nil {
		return nil, 0, err
	}

	lineTotal := (unit + modsTotal) * int64(line.Quantity)
	oi := &domain.OrderItem{
		ID: uuid.New(), OrderID: orderID, VenueID: venueID, MenuItemID: &item.ID,
		VariantID: variantID, StationID: item.StationID, NameSnapshot: item.Name,
		VariantName: variantName, UnitPriceCents: unit, Quantity: line.Quantity,
		LineTotalCents: lineTotal, Notes: strings.TrimSpace(line.Notes), Modifiers: mods,
		CreatedAt: time.Now().UTC(),
	}
	return oi, item.PrepMinutes, nil
}

// snapshotModifiers resolves chosen modifier ids within the item's groups and
// enforces each group's min/max selection rules.
func (s *OrderService) snapshotModifiers(ctx context.Context, item *domain.MenuItem, chosen []uuid.UUID) ([]domain.OrderItemModifier, int64, error) {
	groups, err := s.menu.ListModifierGroups(ctx, item.ID)
	if err != nil {
		return nil, 0, err
	}
	// Index every valid modifier and which group it belongs to.
	type modInfo struct {
		mod     domain.MenuModifier
		groupID uuid.UUID
	}
	byID := map[uuid.UUID]modInfo{}
	for _, g := range groups {
		for _, m := range g.Modifiers {
			byID[m.ID] = modInfo{mod: m, groupID: g.ID}
		}
	}
	perGroup := map[uuid.UUID]int{}
	var out []domain.OrderItemModifier
	var total int64
	for _, id := range chosen {
		info, ok := byID[id]
		if !ok {
			return nil, 0, fmt.Errorf("%w: modifier does not belong to item %q", domain.ErrInvalidInput, item.Name)
		}
		perGroup[info.groupID]++
		total += info.mod.PriceCents
		out = append(out, domain.OrderItemModifier{ModifierID: info.mod.ID, Name: info.mod.Name, PriceCents: info.mod.PriceCents})
	}
	// Enforce selection bounds for every group.
	for _, g := range groups {
		n := perGroup[g.ID]
		if g.Required && n < 1 {
			return nil, 0, fmt.Errorf("%w: group %q requires a selection", domain.ErrInvalidInput, g.Name)
		}
		if n < g.MinSelect {
			return nil, 0, fmt.Errorf("%w: group %q needs at least %d", domain.ErrInvalidInput, g.Name, g.MinSelect)
		}
		if g.MaxSelect > 0 && n > g.MaxSelect {
			return nil, 0, fmt.Errorf("%w: group %q allows at most %d", domain.ErrInvalidInput, g.Name, g.MaxSelect)
		}
	}
	return out, total, nil
}

// Get returns an order with its items and tickets (each ticket carrying its items).
func (s *OrderService) Get(ctx context.Context, venueID, id uuid.UUID) (*domain.Order, error) {
	order, err := s.orders.GetOrder(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	if order.Items, err = s.orders.ListItemsByOrder(ctx, order.ID); err != nil {
		return nil, err
	}
	tickets, err := s.orders.ListTicketsByOrder(ctx, order.ID)
	if err != nil {
		return nil, err
	}
	for i := range tickets {
		items, err := s.orders.ListItemsByTicket(ctx, tickets[i].ID)
		if err != nil {
			return nil, err
		}
		tickets[i].Items = items
	}
	order.Tickets = tickets
	return order, nil
}

// List returns the venue's orders, optionally filtered.
func (s *OrderService) List(ctx context.Context, venueID uuid.UUID, f repository.OrderFilter) ([]domain.Order, error) {
	return s.orders.ListOrders(ctx, venueID, f)
}

// ListTickets returns tickets for station boards / dispatch views.
func (s *OrderService) ListTickets(ctx context.Context, venueID uuid.UUID, f repository.TicketFilter) ([]domain.Ticket, error) {
	tickets, err := s.orders.ListTickets(ctx, venueID, f)
	if err != nil {
		return nil, err
	}
	for i := range tickets {
		items, err := s.orders.ListItemsByTicket(ctx, tickets[i].ID)
		if err != nil {
			return nil, err
		}
		tickets[i].Items = items
	}
	return tickets, nil
}

// AdvanceTicket moves a ticket through its state machine, stamping timestamps,
// dispatching to a waiter when it becomes ready, and recomputing order status.
func (s *OrderService) AdvanceTicket(ctx context.Context, venueID, ticketID uuid.UUID, to domain.TicketStatus) (*domain.Ticket, error) {
	if !domain.ValidTicketStatus(to) {
		return nil, fmt.Errorf("%w: invalid ticket status %q", domain.ErrInvalidInput, to)
	}
	tk, err := s.orders.GetTicket(ctx, venueID, ticketID)
	if err != nil {
		return nil, err
	}
	if !domain.CanTransitionTicket(tk.Status, to) {
		return nil, fmt.Errorf("%w: cannot move ticket from %s to %s", domain.ErrInvalidInput, tk.Status, to)
	}
	now := time.Now().UTC()
	tk.Status = to
	switch to {
	case domain.TicketPreparing:
		tk.PreparingAt = &now
	case domain.TicketReady:
		tk.ReadyAt = &now
	case domain.TicketServed:
		tk.ServedAt = &now
	case domain.TicketCancelled:
		tk.CancelledAt = &now
	}

	var notes []dispatchNote
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		// A ticket that is ready and wants immediate service dispatches now; a
		// with_order ticket is held and released when the whole order is ready.
		if to == domain.TicketReady && tk.ServeTiming == domain.ServeImmediate {
			if note, err := s.assign(ctx, venueID, tk); err != nil {
				return err
			} else if note != nil {
				notes = append(notes, *note)
			}
		}
		if err := s.orders.UpdateTicket(ctx, tk); err != nil {
			return err
		}
		released, err := s.recomputeOrder(ctx, venueID, tk.OrderID, now)
		if err != nil {
			return err
		}
		notes = append(notes, released...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range notes {
		s.notifyWaiter(ctx, venueID, notes[i].waiterID, &notes[i].ticket)
	}
	return s.orders.GetTicket(ctx, venueID, ticketID)
}

// assign picks the lightest-loaded available waiter for a ready ticket and sets
// it on the ticket struct (not persisted here). Returns a note to notify, or nil
// when no waiter is available.
func (s *OrderService) assign(ctx context.Context, venueID uuid.UUID, tk *domain.Ticket) (*dispatchNote, error) {
	w, err := s.waiters.LeastLoadedAvailable(ctx, venueID)
	if err != nil {
		return nil, err
	}
	if w == nil {
		return nil, nil
	}
	tk.AssignedWaiterID = w
	return &dispatchNote{waiterID: *w, ticket: *tk}, nil
}

// recomputeOrder derives the order's status from its tickets, releases any held
// (with_order) tickets once the order is ready, and keeps the dine-in table
// state in step (released to available once the order is done). It returns the
// dispatch notes for any tickets it released.
func (s *OrderService) recomputeOrder(ctx context.Context, venueID, orderID uuid.UUID, now time.Time) ([]dispatchNote, error) {
	order, err := s.orders.GetOrder(ctx, venueID, orderID)
	if err != nil {
		return nil, err
	}
	if order.Status.IsTerminal() {
		return nil, nil
	}
	tickets, err := s.orders.ListTicketsByOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	var active, ready, served, started int
	for _, t := range tickets {
		if t.Status == domain.TicketCancelled {
			continue
		}
		active++
		switch t.Status {
		case domain.TicketReady:
			ready++
		case domain.TicketServed:
			served++
		case domain.TicketPreparing:
			started++
		}
	}

	prev := order.Status
	switch {
	case active == 0:
		order.Status = domain.OrderCancelled
		if order.CancelledAt == nil {
			order.CancelledAt = &now
		}
	case served == active:
		order.Status = domain.OrderServed
		if order.ServedAt == nil {
			order.ServedAt = &now
		}
	case ready+served == active:
		order.Status = domain.OrderReady
		if order.ReadyAt == nil {
			order.ReadyAt = &now
		}
	case started > 0 || ready > 0 || served > 0:
		order.Status = domain.OrderInProgress
	default:
		order.Status = domain.OrderOpen
	}

	if order.Status == prev {
		return nil, nil
	}
	if err := s.orders.UpdateOrder(ctx, order); err != nil {
		return nil, err
	}
	// Release a dine-in table once the order is served/cancelled.
	if order.TableID != nil && (order.Status == domain.OrderServed || order.Status == domain.OrderCancelled) {
		_ = s.tables.SetState(ctx, venueID, *order.TableID, domain.TableAvailable, nil)
	}

	// When the order has just become ready, release any held (with_order)
	// tickets so drinks go out together with the food.
	var notes []dispatchNote
	if order.Status == domain.OrderReady {
		for i := range tickets {
			t := tickets[i]
			if !t.Held() {
				continue
			}
			note, err := s.assign(ctx, venueID, &t)
			if err != nil {
				return nil, err
			}
			if err := s.orders.UpdateTicket(ctx, &t); err != nil {
				return nil, err
			}
			if note != nil {
				notes = append(notes, *note)
			}
		}
	}
	return notes, nil
}

// Cancel cancels an order that has not yet been served, cancelling its live
// tickets and releasing any dine-in table.
func (s *OrderService) Cancel(ctx context.Context, venueID, orderID uuid.UUID, reason string) (*domain.Order, error) {
	order, err := s.orders.GetOrder(ctx, venueID, orderID)
	if err != nil {
		return nil, err
	}
	if order.Status.IsTerminal() {
		return nil, fmt.Errorf("%w: order is already %s", domain.ErrInvalidInput, order.Status)
	}
	if order.Status == domain.OrderServed {
		return nil, fmt.Errorf("%w: a served order cannot be cancelled", domain.ErrInvalidInput)
	}
	now := time.Now().UTC()
	tickets, err := s.orders.ListTicketsByOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		for i := range tickets {
			t := tickets[i]
			if t.Status == domain.TicketServed || t.Status == domain.TicketCancelled {
				continue
			}
			t.Status = domain.TicketCancelled
			t.CancelledAt = &now
			if err := s.orders.UpdateTicket(ctx, &t); err != nil {
				return err
			}
		}
		order.Status = domain.OrderCancelled
		order.CancelledAt = &now
		order.CancelReason = strings.TrimSpace(reason)
		if err := s.orders.UpdateOrder(ctx, order); err != nil {
			return err
		}
		if order.TableID != nil {
			return s.tables.SetState(ctx, venueID, *order.TableID, domain.TableAvailable, nil)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, venueID, orderID)
}

// SetTicketServeTiming sets whether a ticket is served immediately when ready or
// held to go out with the rest of the order (e.g. drinks with the food). This is
// the waiter's answer to "drinks now or with your food?". Setting immediate on a
// ticket that is already ready and held dispatches it right away.
func (s *OrderService) SetTicketServeTiming(ctx context.Context, venueID, ticketID uuid.UUID, timing domain.ServeTiming) (*domain.Ticket, error) {
	if !domain.ValidServeTiming(timing) {
		return nil, fmt.Errorf("%w: invalid serve timing %q", domain.ErrInvalidInput, timing)
	}
	tk, err := s.orders.GetTicket(ctx, venueID, ticketID)
	if err != nil {
		return nil, err
	}
	if tk.Status == domain.TicketServed || tk.Status == domain.TicketCancelled {
		return nil, fmt.Errorf("%w: cannot change serve timing of a %s ticket", domain.ErrInvalidInput, tk.Status)
	}
	tk.ServeTiming = timing
	var note *dispatchNote
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		// Switching a held, ready ticket to immediate releases it now.
		if timing == domain.ServeImmediate && tk.Status == domain.TicketReady && tk.AssignedWaiterID == nil {
			if n, err := s.assign(ctx, venueID, tk); err != nil {
				return err
			} else {
				note = n
			}
		}
		return s.orders.UpdateTicket(ctx, tk)
	})
	if err != nil {
		return nil, err
	}
	if note != nil {
		s.notifyWaiter(ctx, venueID, note.waiterID, &note.ticket)
	}
	return s.orders.GetTicket(ctx, venueID, ticketID)
}

// --- waiter dispatch surface ---

// SetWaiterAvailability toggles a staff member on/off shift for dispatch.
func (s *OrderService) SetWaiterAvailability(ctx context.Context, venueID, userID uuid.UUID, available bool) error {
	return s.waiters.SetAvailability(ctx, venueID, userID, available)
}

// WaiterAvailability reports whether a staff member is on shift for dispatch.
// Someone who has never toggled it is off shift.
func (s *OrderService) WaiterAvailability(ctx context.Context, venueID, userID uuid.UUID) (bool, error) {
	return s.waiters.GetAvailability(ctx, venueID, userID)
}

// --- call a waiter ---

// ListCalls returns the venue's waiter calls (active-only unless all is true).
func (s *OrderService) ListCalls(ctx context.Context, venueID uuid.UUID, all bool) ([]domain.WaiterCall, error) {
	return s.calls.List(ctx, venueID, !all)
}

// MyCalls returns the signed-in waiter's active calls.
func (s *OrderService) MyCalls(ctx context.Context, venueID, userID uuid.UUID) ([]domain.WaiterCall, error) {
	return s.calls.ListForWaiter(ctx, venueID, userID)
}

// AcknowledgeCall marks a call as acknowledged (a waiter is on the way).
func (s *OrderService) AcknowledgeCall(ctx context.Context, venueID, id uuid.UUID) (*domain.WaiterCall, error) {
	if err := s.calls.SetStatus(ctx, venueID, id, domain.CallAcknowledged, time.Now().UTC()); err != nil {
		return nil, err
	}
	return s.calls.GetByID(ctx, venueID, id)
}

// ResolveCall closes a call once the guest has been attended to.
func (s *OrderService) ResolveCall(ctx context.Context, venueID, id uuid.UUID) (*domain.WaiterCall, error) {
	if err := s.calls.SetStatus(ctx, venueID, id, domain.CallResolved, time.Now().UTC()); err != nil {
		return nil, err
	}
	return s.calls.GetByID(ctx, venueID, id)
}

// MyTickets lists tickets currently assigned to a waiter that await delivery.
func (s *OrderService) MyTickets(ctx context.Context, venueID, userID uuid.UUID) ([]domain.Ticket, error) {
	return s.ListTickets(ctx, venueID, repository.TicketFilter{Status: domain.TicketReady, WaiterID: &userID})
}

func (s *OrderService) notifyWaiter(ctx context.Context, venueID, waiterID uuid.UUID, tk *domain.Ticket) {
	if s.notifier == nil {
		return
	}
	vid := venueID
	uid := waiterID
	body := "An order is ready for delivery."
	// Link the staff web app straight to the order. Recipient is a waiter
	// (staff), so no mobile deep link — the mobile app is client-facing.
	webLink := "/orders/" + tk.OrderID.String()
	if err := s.notifier.Notify(ctx, notification.Request{
		VenueID:  &vid,
		UserID:   &uid,
		Channels: []domain.NotificationChannel{domain.ChannelInApp},
		Subject:  "Order ready for delivery",
		Body:     body,
		Template: "ticket_ready",
		WebLink:  &webLink,
		Metadata: map[string]any{"ticket_id": tk.ID.String(), "order_id": tk.OrderID.String()},
	}); err != nil {
		log.Warn().Err(err).Str("waiter", waiterID.String()).Msg("waiter dispatch notification failed")
	}
}
