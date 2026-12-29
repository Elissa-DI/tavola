package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/secret"
)

// OrderService is the orders engine: it places orders (snapshotting menu facts),
// routes each line to a station, drives the ticket state machine, dispatches
// ready tickets to waiters, and keeps order and table state in step.
//
//   - order_service.go   placing, reading and changing orders
//   - order_dispatch.go  what follows from a change: status, waiters, tables
//   - order_notify.go    who is told, and the live event
type OrderService struct {
	venues   repository.VenueRepository
	orders   repository.OrderRepository
	menu     repository.MenuRepository
	tables   repository.TableRepository
	stations repository.StationRepository
	waiters  repository.WaiterRepository
	calls    repository.WaiterCallRepository
	notifier notification.Notifier
	events   VenueEvents
	guests   GuestNotifier
	tx       repository.Tx
}

// NewOrderService constructs an OrderService. events may be nil.
func NewOrderService(
	venues repository.VenueRepository,
	orders repository.OrderRepository,
	menu repository.MenuRepository,
	tables repository.TableRepository,
	stations repository.StationRepository,
	waiters repository.WaiterRepository,
	calls repository.WaiterCallRepository,
	notifier notification.Notifier,
	events VenueEvents,
	tx repository.Tx,
) *OrderService {
	return &OrderService{venues: venues, orders: orders, menu: menu, tables: tables, stations: stations, waiters: waiters,
		calls: calls, notifier: notifier, events: events, tx: tx}
}

// SetGuestNotifier wires news for guests who follow their order on a phone.
// Optional: without it guests only have the tracking page. Called once at startup.
func (s *OrderService) SetGuestNotifier(g GuestNotifier) { s.guests = g }

// OrderActor is the signed-in person changing an order.
type OrderActor struct {
	UserID uuid.UUID
	Can    func(permission string) bool
}

// manages reports whether the actor runs the floor and may act on any station.
func (a OrderActor) manages() bool { return a.Can(domain.PermStationsManage) }

// serves reports whether the actor takes and delivers orders.
func (a OrderActor) serves() bool { return a.Can(domain.PermOrdersCreate) }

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
	Type         domain.OrderType
	TableID      *uuid.UUID
	GuestName    string
	GuestPhone   string
	Notes        string
	DrinksTiming domain.ServeTiming // empty means serve drinks when ready
	Lines        []OrderLineInput
	CreatedBy    *uuid.UUID // nil when the guest placed it
	Source       domain.OrderSource
	ClientKey    string // optional; a repeated key returns the first order
	PayFirst     bool   // hold it until it is paid; counts only when the venue leaves this open
}

// Create places an order: it snapshots each line from the live menu, computes
// totals, splits the lines into one ticket per station and marks a dine-in table
// as ordering, all atomically. Then it tells the staff of each station.
func (s *OrderService) Create(ctx context.Context, venueID uuid.UUID, in CreateOrderInput) (*domain.Order, error) {
	if !domain.ValidOrderType(in.Type) {
		return nil, fmt.Errorf("%w: invalid order type %q", domain.ErrInvalidInput, in.Type)
	}
	if len(in.Lines) == 0 {
		return nil, fmt.Errorf("%w: an order needs at least one item", domain.ErrInvalidInput)
	}
	if in.DrinksTiming == "" {
		in.DrinksTiming = domain.ServeImmediate
	}
	if !domain.ValidServeTiming(in.DrinksTiming) {
		return nil, fmt.Errorf("%w: invalid drinks timing %q", domain.ErrInvalidInput, in.DrinksTiming)
	}
	if in.Source == "" {
		in.Source = domain.SourceStaff
	}
	phone, err := cleanPhone(in.GuestPhone)
	if err != nil {
		return nil, err
	}
	if in.Type != domain.OrderDineIn {
		in.TableID = nil // only dine-in orders carry a table
	}
	if in.ClientKey != "" {
		if prev, err := s.replay(ctx, venueID, in); prev != nil || err != nil {
			return prev, err
		}
	}

	// Dine-in requires a real, active table in this venue.
	if in.Type == domain.OrderDineIn {
		if in.TableID == nil {
			return nil, fmt.Errorf("%w: dine-in orders require a table", domain.ErrInvalidInput)
		}
		t, err := s.tables.GetByID(ctx, venueID, *in.TableID)
		if err != nil || !t.Active {
			return nil, fmt.Errorf("%w: table not found in this venue", domain.ErrInvalidInput)
		}
	}

	venue, err := s.venues.GetByID(ctx, venueID)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	order := &domain.Order{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, TableID: in.TableID, Type: in.Type, Status: domain.OrderOpen,
		GuestName: strings.TrimSpace(in.GuestName), GuestPhone: phone,
		Notes: strings.TrimSpace(in.Notes), CreatedBy: in.CreatedBy, PlacedAt: now,
		Source: in.Source, DrinksTiming: in.DrinksTiming, ClientKey: in.ClientKey,
	}
	if in.Source == domain.SourceGuest {
		token, err := secret.Token(24)
		if err != nil {
			return nil, err
		}
		order.PublicToken = token
	}

	router, err := s.newRouter(ctx, venueID)
	if err != nil {
		return nil, err
	}
	var items []*domain.OrderItem
	var tickets []*domain.Ticket
	byStation := map[uuid.UUID]*domain.Ticket{} // uuid.Nil holds unrouted lines
	maxPrep := 0
	var refused []LineProblem
	for i, line := range in.Lines {
		oi, dish, err := s.snapshotLine(ctx, venueID, order.ID, line, in.Source == domain.SourceGuest)
		var problem *LineProblem
		if errors.As(err, &problem) {
			problem.Index = i
			refused = append(refused, *problem)
			continue
		}
		if err != nil {
			return nil, err
		}
		if order.Currency == "" {
			order.Currency = dish.Currency
		}
		order.SubtotalCents += oi.LineTotalCents

		station, err := router.route(ctx, dish)
		if err != nil {
			return nil, err
		}
		key, kind := uuid.Nil, domain.StationOther
		oi.StationID = nil
		if station != nil {
			key, kind, oi.StationID = station.ID, station.Kind, &station.ID
		}
		tk := byStation[key]
		if tk == nil {
			tk = &domain.Ticket{
				BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
				VenueID:    venueID, OrderID: order.ID, StationID: oi.StationID,
				Status: domain.TicketQueued, ServeTiming: domain.ServeTimingFor(kind, in.DrinksTiming),
				QueuedAt: now,
			}
			byStation[key] = tk
			tickets = append(tickets, tk)
		}
		oi.TicketID = &tk.ID
		tk.EstPrepMinutes = max(tk.EstPrepMinutes, dish.PrepMinutes)
		maxPrep = max(maxPrep, dish.PrepMinutes)
		items = append(items, oi)
	}
	if len(refused) > 0 {
		return nil, &RefusedLinesError{Lines: refused}
	}
	if order.Currency == "" {
		order.Currency = "USD"
	}
	// Nothing to pay means nothing to wait for.
	order.PayFirst = order.SubtotalCents > 0 && venue.PayTiming.Holds(in.PayFirst)
	if in.Type == domain.OrderRemote && maxPrep > 0 {
		eta := now.Add(time.Duration(maxPrep) * time.Minute)
		order.ETAAt = &eta
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.orders.CreateOrder(ctx, order); err != nil {
			return err
		}
		for _, tk := range tickets {
			if err := s.orders.CreateTicket(ctx, tk); err != nil {
				return err
			}
		}
		for _, oi := range items {
			if err := s.orders.CreateOrderItem(ctx, oi); err != nil {
				return err
			}
		}
		if order.TableID != nil {
			return s.orders.OccupyTable(ctx, venueID, *order.TableID)
		}
		return nil
	})
	if errors.Is(err, domain.ErrConflict) && in.ClientKey != "" {
		// The same request arrived twice at once and the other one won.
		if prev, perr := s.replay(ctx, venueID, in); prev != nil || perr != nil {
			return prev, perr
		}
	}
	if err != nil {
		return nil, err
	}
	placed, err := s.Get(ctx, venueID, order.ID)
	if err != nil {
		return nil, err
	}
	if placed.AwaitingPayment() {
		s.notifyPaymentDue(ctx, placed)
	} else {
		s.notifyPlaced(ctx, placed)
	}
	s.publish(venueID, eventOrders, order.ID)
	return placed, nil
}

// cleanPhone accepts the usual ways to write a phone number and keeps it as typed.
func cleanPhone(raw string) (string, error) {
	phone := strings.TrimSpace(raw)
	if phone == "" {
		return "", nil
	}
	digits := 0
	for i, r := range phone {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+' && i == 0, strings.ContainsRune(" -().", r):
		default:
			return "", fmt.Errorf("%w: enter a valid phone number, for example +250 788 000 000", domain.ErrInvalidInput)
		}
	}
	if digits < 7 || digits > 15 {
		return "", fmt.Errorf("%w: enter a valid phone number, for example +250 788 000 000", domain.ErrInvalidInput)
	}
	return phone, nil
}

// replay returns the order already placed with this client key, if any. A key
// that belongs to another table or person is refused, never disclosed.
func (s *OrderService) replay(ctx context.Context, venueID uuid.UUID, in CreateOrderInput) (*domain.Order, error) {
	prev, err := s.orders.GetOrderByClientKey(ctx, venueID, in.ClientKey)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if prev.Source != in.Source || !sameID(prev.CreatedBy, in.CreatedBy) || !sameID(prev.TableID, in.TableID) {
		return nil, domain.ErrConflict
	}
	return s.Get(ctx, venueID, prev.ID)
}

func sameID(a, b *uuid.UUID) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// stationRouter decides which station prepares a dish. It loads the rest of the
// menu only when a dish names no usable station.
type stationRouter struct {
	menu     repository.MenuRepository
	venueID  uuid.UUID
	stations []domain.Station
	dishes   []domain.MenuItem
	loaded   bool
}

func (s *OrderService) newRouter(ctx context.Context, venueID uuid.UUID) (*stationRouter, error) {
	stations, err := s.stations.ListByVenue(ctx, venueID)
	if err != nil {
		return nil, err
	}
	return &stationRouter{menu: s.menu, venueID: venueID, stations: stations}, nil
}

func (r *stationRouter) route(ctx context.Context, dish *domain.MenuItem) (*domain.Station, error) {
	if st := domain.RouteDish(*dish, nil, r.stations); st != nil {
		return st, nil
	}
	if !r.loaded {
		dishes, err := r.menu.ListItems(ctx, r.venueID)
		if err != nil {
			return nil, err
		}
		r.dishes, r.loaded = dishes, true
	}
	return domain.RouteDish(*dish, r.dishes, r.stations), nil
}

// snapshotLine validates one requested line against the live menu and returns a
// fully snapshotted order item plus the dish. Guests only get what their menu
// page shows: dishes of active categories, with a size picked when there are sizes.
func (s *OrderService) snapshotLine(ctx context.Context, venueID, orderID uuid.UUID, line OrderLineInput, guest bool) (*domain.OrderItem, *domain.MenuItem, error) {
	if line.Quantity <= 0 {
		return nil, nil, fmt.Errorf("%w: quantity must be at least 1", domain.ErrInvalidInput)
	}
	item, err := s.menu.GetItem(ctx, venueID, line.MenuItemID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil, unavailable("a dish in this order is no longer on the menu")
	}
	if err != nil {
		return nil, nil, err
	}
	if !item.Available {
		return nil, nil, unavailable(fmt.Sprintf("%q is not available", item.Name))
	}

	if guest {
		if cat, err := s.menu.GetCategory(ctx, venueID, item.CategoryID); err != nil || !cat.Active {
			return nil, nil, unavailable(fmt.Sprintf("%q is not available", item.Name))
		}
	}

	unit := item.PriceCents
	variantName := ""
	var variantID *uuid.UUID
	if line.VariantID != nil || guest {
		variants, err := s.menu.ListVariants(ctx, item.ID)
		if err != nil {
			return nil, nil, err
		}
		if line.VariantID == nil && len(variants) > 0 {
			return nil, nil, chooseAgain(fmt.Sprintf("choose an option for %q", item.Name))
		}
		matched := false
		for _, v := range variants {
			if line.VariantID != nil && v.ID == *line.VariantID {
				unit, variantName, variantID, matched = v.PriceCents, v.Name, &v.ID, true
				break
			}
		}
		if line.VariantID != nil && !matched {
			return nil, nil, chooseAgain(optionsChanged(item))
		}
	}

	// Validate + snapshot modifiers against the item's groups, enforcing bounds.
	mods, modsTotal, err := s.snapshotModifiers(ctx, item, line.ModifierIDs)
	if err != nil {
		return nil, nil, err
	}

	// Discount modifiers can lower a price, never below zero.
	lineTotal := max(unit+modsTotal, 0) * int64(line.Quantity)
	oi := &domain.OrderItem{
		ID: uuid.New(), OrderID: orderID, VenueID: venueID, MenuItemID: &item.ID,
		VariantID: variantID, NameSnapshot: item.Name,
		VariantName: variantName, UnitPriceCents: unit, Quantity: line.Quantity,
		LineTotalCents: lineTotal, Notes: strings.TrimSpace(line.Notes), Modifiers: mods,
		CreatedAt: time.Now().UTC(),
	}
	return oi, item, nil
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
	picked := map[uuid.UUID]bool{}
	var out []domain.OrderItemModifier
	var total int64
	for _, id := range chosen {
		info, ok := byID[id]
		if !ok {
			return nil, 0, chooseAgain(optionsChanged(item))
		}
		if picked[id] {
			return nil, 0, chooseAgain(fmt.Sprintf("%q was chosen twice", info.mod.Name))
		}
		picked[id] = true
		perGroup[info.groupID]++
		total += info.mod.PriceCents
		out = append(out, domain.OrderItemModifier{ModifierID: info.mod.ID, Name: info.mod.Name, PriceCents: info.mod.PriceCents})
	}
	// Enforce selection bounds for every group.
	for _, g := range groups {
		n := perGroup[g.ID]
		if g.Required && n < 1 {
			return nil, 0, chooseAgain(fmt.Sprintf("%q needs a choice from %q", item.Name, g.Name))
		}
		if n < g.MinSelect {
			return nil, 0, chooseAgain(fmt.Sprintf("%q needs at least %d from %q", item.Name, g.MinSelect, g.Name))
		}
		if g.MaxSelect > 0 && n > g.MaxSelect {
			return nil, 0, chooseAgain(fmt.Sprintf("%q takes at most %d from %q", item.Name, g.MaxSelect, g.Name))
		}
	}
	return out, total, nil
}

// Get returns an order with its tickets, each carrying its lines. Items lists
// every line, including those of cancelled tickets.
func (s *OrderService) Get(ctx context.Context, venueID, id uuid.UUID) (*domain.Order, error) {
	order, err := s.orders.GetOrder(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	return order, s.loadTickets(ctx, order)
}

func (s *OrderService) loadTickets(ctx context.Context, order *domain.Order) error {
	tickets, err := s.orders.ListTicketsByOrder(ctx, order.ID)
	if err != nil {
		return err
	}
	order.Tickets, order.Items = tickets, nil
	for _, t := range tickets {
		order.Items = append(order.Items, t.Items...)
	}
	return nil
}

// List returns the venue's orders, optionally filtered.
func (s *OrderService) List(ctx context.Context, venueID uuid.UUID, f repository.OrderFilter) ([]domain.Order, error) {
	return s.orders.ListOrders(ctx, venueID, f)
}

// ListTickets returns tickets with their lines and order context.
func (s *OrderService) ListTickets(ctx context.Context, venueID uuid.UUID, f repository.TicketFilter) ([]domain.Ticket, error) {
	return s.orders.ListTickets(ctx, venueID, f)
}

// MyTickets lists the ready tickets a waiter has to deliver.
func (s *OrderService) MyTickets(ctx context.Context, venueID, userID uuid.UUID) ([]domain.Ticket, error) {
	return s.orders.ListTickets(ctx, venueID, repository.TicketFilter{
		Statuses: []domain.TicketStatus{domain.TicketReady}, WaiterID: &userID,
	})
}

// boardReadyFor is how long an undelivered ready ticket stays on boards and is
// retried by the dispatch job. Anything older was forgotten, not waiting.
const boardReadyFor = 12 * time.Hour

// Board is what one person sees on the station board.
type Board struct {
	Stations []domain.Station `json:"stations"`
	Tickets  []domain.Ticket  `json:"tickets"`
	// All is true for managers, who see every station and unrouted tickets.
	All bool `json:"all"`
}

// Board returns the live tickets of the stations the actor works. Managers get
// every active station, plus tickets that still need a station.
func (s *OrderService) Board(ctx context.Context, venueID uuid.UUID, actor OrderActor) (*Board, error) {
	since := time.Now().UTC().Add(-boardReadyFor)
	filter := repository.TicketFilter{
		Statuses:   []domain.TicketStatus{domain.TicketQueued, domain.TicketPreparing, domain.TicketReady},
		ReadySince: &since,
	}
	board := &Board{All: actor.manages(), Stations: []domain.Station{}, Tickets: []domain.Ticket{}}
	if board.All {
		all, err := s.stations.ListByVenue(ctx, venueID)
		if err != nil {
			return nil, err
		}
		for _, st := range all {
			if st.Active {
				board.Stations = append(board.Stations, st)
			}
		}
	} else {
		mine, err := s.stations.ListForWorker(ctx, venueID, actor.UserID)
		if err != nil || len(mine) == 0 {
			return board, err
		}
		board.Stations = mine
		for _, st := range mine {
			filter.StationIDs = append(filter.StationIDs, st.ID)
		}
	}
	tickets, err := s.orders.ListTickets(ctx, venueID, filter)
	if err != nil {
		return nil, err
	}
	board.Tickets = tickets
	return board, nil
}

// AdvanceTicket moves a ticket through its state machine. Station staff move
// tickets of their own stations, whoever serves may mark one served, and
// managers may do all of it. Repeating a move that already happened is a no-op.
func (s *OrderService) AdvanceTicket(ctx context.Context, venueID, ticketID uuid.UUID, to domain.TicketStatus, actor OrderActor) (*domain.Ticket, error) {
	if !domain.ValidTicketStatus(to) {
		return nil, fmt.Errorf("%w: invalid ticket status %q", domain.ErrInvalidInput, to)
	}
	tk, err := s.orders.GetTicket(ctx, venueID, ticketID)
	if err != nil {
		return nil, err
	}
	if err := s.mayAdvance(ctx, venueID, tk, to, actor); err != nil {
		return nil, err
	}
	err = s.change(ctx, venueID, tk.OrderID, actor.UserID, func(ctx context.Context, now time.Time, out *outcome) error {
		tk, err := s.orders.GetTicket(ctx, venueID, ticketID)
		if err != nil {
			return err
		}
		if tk.Status == to {
			return nil
		}
		if !domain.CanTransitionTicket(tk.Status, to) {
			return fmt.Errorf("%w: cannot move ticket from %s to %s", domain.ErrInvalidInput, tk.Status, to)
		}
		if to != domain.TicketCancelled {
			if err := s.refuseIfUnpaid(ctx, venueID, tk.OrderID); err != nil {
				return err
			}
		}
		if to == domain.TicketCancelled {
			if err := s.refuseIfBilled(ctx, venueID, tk.OrderID); err != nil {
				return err
			}
		}
		was := tk.Status
		tk.Status = to
		switch to {
		case domain.TicketPreparing:
			tk.PreparingAt = &now
			out.started = append(out.started, ticketID)
		case domain.TicketReady:
			tk.ReadyAt = &now
			out.ready = append(out.ready, ticketID)
		case domain.TicketServed:
			tk.ServedAt = &now
			if tk.AssignedWaiterID == nil {
				tk.AssignedWaiterID, tk.AssignedAt = &actor.UserID, &now
			}
		case domain.TicketCancelled:
			tk.CancelledAt = &now
			out.cancelled = append(out.cancelled, cancelledTicket{id: ticketID, was: was})
		}
		out.changed = true
		return s.orders.UpdateTicket(ctx, tk)
	})
	if err != nil {
		return nil, err
	}
	return s.ticketWithItems(ctx, venueID, tk.OrderID, ticketID)
}

// refuseIfUnpaid stops work on an order that has to be paid first.
func (s *OrderService) refuseIfUnpaid(ctx context.Context, venueID, orderID uuid.UUID) error {
	order, err := s.orders.GetOrder(ctx, venueID, orderID)
	if err != nil {
		return err
	}
	if order.AwaitingPayment() {
		return fmt.Errorf("%w: this order has to be paid before it is prepared", domain.ErrInvalidInput)
	}
	return nil
}

// Release sends a pay-first order to the stations without waiting for payment:
// the guest pays at the end after all. Where paying first is the house rule, only
// someone who runs the floor makes that exception. Releasing twice changes nothing.
func (s *OrderService) Release(ctx context.Context, venueID, orderID uuid.UUID, actor OrderActor) (*domain.Order, error) {
	venue, err := s.venues.GetByID(ctx, venueID)
	if err != nil {
		return nil, err
	}
	if venue.PayTiming == domain.PayFirst && !actor.manages() {
		return nil, fmt.Errorf("%w: guests pay first here. A manager can make an exception", domain.ErrForbidden)
	}
	released := false
	err = s.change(ctx, venueID, orderID, actor.UserID, func(ctx context.Context, now time.Time, out *outcome) error {
		order, err := s.orders.GetOrder(ctx, venueID, orderID)
		if err != nil {
			return err
		}
		if !order.AwaitingPayment() {
			return nil
		}
		order.PayFirst, order.ReleasedAt = false, &now
		released, out.changed = true, true
		return s.orders.UpdateOrder(ctx, order)
	})
	if err != nil {
		return nil, err
	}
	order, err := s.Get(ctx, venueID, orderID)
	if err == nil && released {
		s.notifyPlaced(ctx, order)
	}
	return order, err
}

// refuseIfBilled stops a cancellation that would leave the guest's bill charging
// for food they no longer get. The caller holds the order's lock, and billing
// takes the same lock, so the two cannot cross.
func (s *OrderService) refuseIfBilled(ctx context.Context, venueID, orderID uuid.UUID) error {
	number, err := s.orders.OpenBillNumber(ctx, venueID, orderID)
	if err != nil {
		return err
	}
	if number != "" {
		return fmt.Errorf("%w: this order is already on bill %s; void or refund that bill first", domain.ErrInvalidInput, number)
	}
	return nil
}

func (s *OrderService) mayAdvance(ctx context.Context, venueID uuid.UUID, tk *domain.Ticket, to domain.TicketStatus, actor OrderActor) error {
	switch to {
	case domain.TicketCancelled:
		if actor.Can(domain.PermOrdersCancel) {
			return nil
		}
		return fmt.Errorf("%w: only someone who can cancel orders may cancel a ticket", domain.ErrForbidden)
	case domain.TicketServed:
		if actor.manages() || actor.serves() {
			return nil
		}
		return fmt.Errorf("%w: a waiter marks tickets as served", domain.ErrForbidden)
	default:
		if actor.manages() {
			return nil
		}
		if tk.StationID != nil {
			mine, err := s.stations.ListForWorker(ctx, venueID, actor.UserID)
			if err != nil {
				return err
			}
			for _, st := range mine {
				if st.ID == *tk.StationID {
					return nil
				}
			}
		}
		return fmt.Errorf("%w: this ticket belongs to a station you do not work at", domain.ErrForbidden)
	}
}

// ticketWithItems reads one ticket the way lists do, with its lines.
func (s *OrderService) ticketWithItems(ctx context.Context, venueID, orderID, ticketID uuid.UUID) (*domain.Ticket, error) {
	tickets, err := s.orders.ListTicketsByOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	for i := range tickets {
		if tickets[i].ID == ticketID && tickets[i].VenueID == venueID {
			return &tickets[i], nil
		}
	}
	return nil, domain.ErrNotFound
}

// Cancel cancels everything on an order that has not been served. What was
// already served stays on the bill, so such an order ends up served, not
// cancelled.
func (s *OrderService) Cancel(ctx context.Context, venueID, orderID uuid.UUID, reason string, actor OrderActor) (*domain.Order, error) {
	err := s.change(ctx, venueID, orderID, actor.UserID, func(ctx context.Context, now time.Time, out *outcome) error {
		order, err := s.Get(ctx, venueID, orderID)
		if err != nil {
			return err
		}
		if order.Status.IsTerminal() {
			return fmt.Errorf("%w: order is already %s", domain.ErrInvalidInput, order.Status)
		}
		if order.Status == domain.OrderServed {
			return fmt.Errorf("%w: a served order cannot be cancelled", domain.ErrInvalidInput)
		}
		if err := s.refuseIfBilled(ctx, venueID, orderID); err != nil {
			return err
		}
		order.CancelReason = strings.TrimSpace(reason)
		if err := s.orders.UpdateOrder(ctx, order); err != nil {
			return err
		}
		for i := range order.Tickets {
			t := order.Tickets[i]
			if !t.Undelivered() {
				continue
			}
			out.cancelled = append(out.cancelled, cancelledTicket{id: t.ID, was: t.Status})
			t.Status, t.CancelledAt = domain.TicketCancelled, &now
			if err := s.orders.UpdateTicket(ctx, &t); err != nil {
				return err
			}
		}
		out.changed = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, venueID, orderID)
}

// SetTicketServeTiming changes the answer to "now, or with the food?" after the
// order was placed. Switching a held ticket to immediate dispatches it at once.
func (s *OrderService) SetTicketServeTiming(ctx context.Context, venueID, ticketID uuid.UUID, timing domain.ServeTiming, actor OrderActor) (*domain.Ticket, error) {
	if !domain.ValidServeTiming(timing) {
		return nil, fmt.Errorf("%w: invalid serve timing %q", domain.ErrInvalidInput, timing)
	}
	tk, err := s.orders.GetTicket(ctx, venueID, ticketID)
	if err != nil {
		return nil, err
	}
	if !actor.manages() && !actor.serves() {
		return nil, fmt.Errorf("%w: whoever takes the order decides when it is served", domain.ErrForbidden)
	}
	err = s.change(ctx, venueID, tk.OrderID, actor.UserID, func(ctx context.Context, _ time.Time, out *outcome) error {
		tk, err := s.orders.GetTicket(ctx, venueID, ticketID)
		if err != nil {
			return err
		}
		if !tk.Undelivered() {
			return fmt.Errorf("%w: cannot change serve timing of a %s ticket", domain.ErrInvalidInput, tk.Status)
		}
		if tk.AssignedWaiterID != nil {
			return fmt.Errorf("%w: a waiter is already bringing this ticket", domain.ErrInvalidInput)
		}
		tk.ServeTiming = timing
		out.changed = true
		return s.orders.UpdateTicket(ctx, tk)
	})
	if err != nil {
		return nil, err
	}
	return s.ticketWithItems(ctx, venueID, tk.OrderID, ticketID)
}

// SetTicketStation sends a ticket to another station: the way out for a ticket
// no station could be determined for, or one sent to the wrong place.
func (s *OrderService) SetTicketStation(ctx context.Context, venueID, ticketID, stationID uuid.UUID, actor OrderActor) (*domain.Ticket, error) {
	tk, err := s.orders.GetTicket(ctx, venueID, ticketID)
	if err != nil {
		return nil, err
	}
	station, err := s.stations.GetByID(ctx, venueID, stationID)
	if err != nil {
		return nil, err
	}
	if !station.Active {
		return nil, fmt.Errorf("%w: %s is not active", domain.ErrInvalidInput, station.Name)
	}
	moved := false
	err = s.change(ctx, venueID, tk.OrderID, actor.UserID, func(ctx context.Context, _ time.Time, out *outcome) error {
		order, err := s.orders.GetOrder(ctx, venueID, tk.OrderID)
		if err != nil {
			return err
		}
		tk, err := s.orders.GetTicket(ctx, venueID, ticketID)
		if err != nil {
			return err
		}
		if tk.StationID != nil && *tk.StationID == stationID {
			return nil
		}
		if tk.Status != domain.TicketQueued {
			return fmt.Errorf("%w: only a ticket nobody has started can move to another station", domain.ErrInvalidInput)
		}
		tk.ServeTiming = domain.ServeTimingFor(station.Kind, order.DrinksTiming)
		if err := s.orders.UpdateTicket(ctx, tk); err != nil {
			return err
		}
		moved, out.changed = true, true
		return s.orders.SetTicketStation(ctx, venueID, ticketID, stationID)
	})
	if err != nil {
		return nil, err
	}
	fresh, err := s.ticketWithItems(ctx, venueID, tk.OrderID, ticketID)
	if err != nil {
		return nil, err
	}
	// Its station hears about a pay-first order once it is paid.
	if moved && s.refuseIfUnpaid(ctx, venueID, tk.OrderID) == nil {
		s.notifyStations(ctx, venueID, orderPlace(fresh.TableLabel, fresh.OrderType, fresh.GuestName), []domain.Ticket{*fresh})
	}
	return fresh, nil
}

// --- shift ---

// SetWaiterAvailability puts a staff member on or off shift, then hands waiting
// tickets to them or theirs to somebody else.
func (s *OrderService) SetWaiterAvailability(ctx context.Context, venueID, userID uuid.UUID, available bool) error {
	if err := s.waiters.SetAvailability(ctx, venueID, userID, available); err != nil {
		return err
	}
	s.AvailabilityChanged(ctx, venueID)
	return nil
}

// WaiterAvailability reports whether a staff member is on shift for dispatch.
// Someone who has never toggled it is off shift.
func (s *OrderService) WaiterAvailability(ctx context.Context, venueID, userID uuid.UUID) (bool, error) {
	return s.waiters.GetAvailability(ctx, venueID, userID)
}

// --- calls ---

// ListCalls returns the venue's waiter calls (active-only unless all is true).
func (s *OrderService) ListCalls(ctx context.Context, venueID uuid.UUID, all bool) ([]domain.WaiterCall, error) {
	return s.calls.List(ctx, venueID, !all)
}

// MyCalls returns the signed-in waiter's active calls.
func (s *OrderService) MyCalls(ctx context.Context, venueID, userID uuid.UUID) ([]domain.WaiterCall, error) {
	return s.calls.ListForWaiter(ctx, venueID, userID)
}

// AcknowledgeCall marks a pending call as being handled.
func (s *OrderService) AcknowledgeCall(ctx context.Context, venueID, id uuid.UUID) (*domain.WaiterCall, error) {
	return s.setCallStatus(ctx, venueID, id, domain.CallAcknowledged)
}

// ResolveCall closes a call once the guest has been attended to.
func (s *OrderService) ResolveCall(ctx context.Context, venueID, id uuid.UUID) (*domain.WaiterCall, error) {
	return s.setCallStatus(ctx, venueID, id, domain.CallResolved)
}

func (s *OrderService) setCallStatus(ctx context.Context, venueID, id uuid.UUID, to domain.WaiterCallStatus) (*domain.WaiterCall, error) {
	call, err := s.calls.GetByID(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	// Repeats and late taps change nothing; a resolved call never reopens.
	if call.Status == to || call.Status == domain.CallResolved {
		return call, nil
	}
	if err := s.calls.SetStatus(ctx, venueID, id, to, time.Now().UTC()); err != nil {
		return nil, err
	}
	s.publish(venueID, eventCalls, uuid.Nil)
	return s.calls.GetByID(ctx, venueID, id)
}

// RaiseCall records a guest's call from a table and sends a waiter. It reports
// whether one was on shift to be told; if not, managers are told instead.
func (s *OrderService) RaiseCall(ctx context.Context, venueID uuid.UUID, table *domain.Table, note string) (bool, error) {
	call := &domain.WaiterCall{
		ID: uuid.New(), VenueID: venueID, TableID: &table.ID, TableLabel: table.Label,
		Note: strings.TrimSpace(note), Status: domain.CallPending, CreatedAt: time.Now().UTC(),
	}
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		w, err := s.waiters.PickWaiter(ctx, venueID, nil, nil, call.CreatedAt)
		if err != nil {
			return err
		}
		call.WaiterID = w
		return s.calls.Create(ctx, call)
	})
	if err != nil {
		return false, err
	}
	if call.WaiterID != nil {
		s.notifyCall(ctx, call)
	} else {
		s.notifyCallWaiting(ctx, call)
	}
	s.publish(venueID, eventCalls, uuid.Nil)
	return call.WaiterID != nil, nil
}
