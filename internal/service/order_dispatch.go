package service

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// callWaitingFor is how long an unanswered table call is still worth sending
// somebody to.
const callWaitingFor = 2 * time.Hour

type cancelledTicket struct {
	id  uuid.UUID
	was domain.TicketStatus
}

// outcome collects what a change did, so people are told after it commits.
type outcome struct {
	changed   bool
	started   []uuid.UUID
	ready     []uuid.UUID
	cancelled []cancelledTicket
	assigned  []uuid.UUID // tickets that just got a waiter
	waiting   []uuid.UUID // ready tickets managers must hear about: nobody on shift
}

// change runs fn on one order inside a transaction that holds the order's lock,
// brings status, waiters and table back in step, and tells people afterwards.
// The lock matters: two stations finishing at once must see each other, or the
// order would never become ready and held drinks would never go out.
func (s *OrderService) change(ctx context.Context, venueID, orderID, actorID uuid.UUID, fn func(ctx context.Context, now time.Time, out *outcome) error) error {
	out := &outcome{}
	now := time.Now().UTC()
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.orders.LockOrder(ctx, venueID, orderID); err != nil {
			return err
		}
		if fn != nil {
			if err := fn(ctx, now, out); err != nil {
				return err
			}
			if !out.changed {
				return nil
			}
		}
		return s.settle(ctx, venueID, orderID, now, out)
	})
	if err != nil {
		return err
	}
	if out.changed {
		s.notifyOutcome(ctx, venueID, orderID, actorID, out)
		s.publish(venueID, eventOrders, orderID)
	}
	return nil
}

// settle derives the order's status and total from its tickets, sends waiters to
// ready tickets, and moves the table along. The caller holds the order's lock.
func (s *OrderService) settle(ctx context.Context, venueID, orderID uuid.UUID, now time.Time, out *outcome) error {
	order, err := s.Get(ctx, venueID, orderID)
	if err != nil {
		return err
	}
	// Orders paid while food was still cooking used to be completed at once.
	// Such an order stays completed, but its tickets still have to be delivered.
	if !order.Status.IsTerminal() {
		if err := s.updateFromTickets(ctx, order, now); err != nil {
			return err
		}
	}
	if err := s.assignWaiters(ctx, order, now, out); err != nil {
		return err
	}
	return s.updateTable(ctx, order)
}

func (s *OrderService) updateFromTickets(ctx context.Context, order *domain.Order, now time.Time) error {
	status := domain.DeriveOrderStatus(order.Tickets)
	subtotal := order.SubtotalCents
	if status != domain.OrderCancelled {
		subtotal = domain.BillableCents(order.Tickets)
	}
	// Served and already paid for: nothing is left to do.
	if status == domain.OrderServed && order.Bill.Settled() {
		status = domain.OrderCompleted
	}
	if status == order.Status && subtotal == order.SubtotalCents {
		return nil
	}
	order.Status, order.SubtotalCents = status, subtotal
	stamp := func(at **time.Time) {
		if *at == nil {
			*at = &now
		}
	}
	switch status {
	case domain.OrderReady:
		stamp(&order.ReadyAt)
	case domain.OrderServed:
		stamp(&order.ServedAt)
	case domain.OrderCompleted:
		stamp(&order.ServedAt)
		stamp(&order.CompletedAt)
	case domain.OrderCancelled:
		stamp(&order.CancelledAt)
	}
	return s.orders.UpdateOrder(ctx, order)
}

func (s *OrderService) updateTable(ctx context.Context, order *domain.Order) error {
	if order.TableID == nil {
		return nil
	}
	for _, t := range order.Tickets {
		if t.Undelivered() {
			return nil
		}
	}
	if order.Status.IsTerminal() {
		return s.orders.ReleaseTableIfIdle(ctx, order.VenueID, *order.TableID)
	}
	// Served but not paid: the guests are still there.
	return s.orders.SeatTable(ctx, order.VenueID, *order.TableID)
}

// assignWaiters gives every ready ticket that should go out now to the
// lightest-loaded waiter on shift. Tickets that waited for the rest of the order
// go with whoever is already bringing it.
func (s *OrderService) assignWaiters(ctx context.Context, order *domain.Order, now time.Time, out *outcome) error {
	idx := domain.AwaitingWaiter(order.Tickets)
	if len(idx) == 0 {
		return nil
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return order.Tickets[idx[a]].ServeTiming == domain.ServeImmediate &&
			order.Tickets[idx[b]].ServeTiming != domain.ServeImmediate
	})
	var mate *uuid.UUID
	for _, t := range order.Tickets {
		if t.Status == domain.TicketReady && t.AssignedWaiterID != nil {
			mate = t.AssignedWaiterID
		}
	}
	for _, i := range idx {
		t := &order.Tickets[i]
		waiter, err := s.waiters.PickWaiter(ctx, order.VenueID, mate, order.CreatedBy, order.PlacedAt)
		if err != nil {
			return err
		}
		if waiter == nil {
			if t.WaitingNotifiedAt != nil {
				continue
			}
			t.WaitingNotifiedAt = &now
			out.waiting = append(out.waiting, t.ID)
		} else {
			t.AssignedWaiterID, t.AssignedAt, mate = waiter, &now, waiter
			out.assigned = append(out.assigned, t.ID)
		}
		out.changed = true
		if err := s.orders.UpdateTicket(ctx, t); err != nil {
			return err
		}
	}
	return nil
}

// AvailabilityChanged re-dispatches one venue after somebody went on or off
// shift. Anything that writes waiter availability should call it; if it does
// not, the dispatch job catches up within a minute. Failures are logged, since
// the shift change itself already happened.
func (s *OrderService) AvailabilityChanged(ctx context.Context, venueID uuid.UUID) {
	if err := s.redispatch(context.WithoutCancel(ctx), &venueID); err != nil {
		log.Error().Err(err).Str("venue", venueID.String()).Msg("re-dispatch after a shift change failed")
	}
}

// redispatch takes undelivered work from people who went off shift and hands out
// everything that is waiting for a waiter. A nil venue means every venue.
func (s *OrderService) redispatch(ctx context.Context, venueID *uuid.UUID) error {
	released, err := s.orders.ReleaseOffShiftTickets(ctx, venueID)
	if err != nil {
		return err
	}
	waiting, err := s.orders.ListOrdersAwaitingWaiter(ctx, venueID, time.Now().UTC().Add(-boardReadyFor))
	if err != nil {
		return err
	}
	seen := map[repository.OrderRef]bool{}
	for _, ref := range append(waiting, released...) {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		if err := s.change(ctx, ref.VenueID, ref.OrderID, uuid.Nil, nil); err != nil {
			// One bad order must not stop the others.
			log.Error().Err(err).Str("order", ref.OrderID.String()).Msg("dispatch failed")
		}
	}
	return s.redispatchCalls(ctx, venueID)
}

func (s *OrderService) redispatchCalls(ctx context.Context, venueID *uuid.UUID) error {
	if err := s.calls.ReleaseOffShift(ctx, venueID); err != nil {
		return err
	}
	waiting, err := s.calls.ListWaiting(ctx, venueID, time.Now().UTC().Add(-callWaitingFor))
	if err != nil {
		return err
	}
	for i := range waiting {
		call := &waiting[i]
		sent := false
		err := s.tx.WithTx(ctx, func(ctx context.Context) error {
			w, err := s.waiters.PickWaiter(ctx, call.VenueID, nil, nil, call.CreatedAt)
			if err != nil || w == nil {
				return err
			}
			call.WaiterID = w
			sent, err = s.calls.Assign(ctx, call.ID, *w)
			return err
		})
		if err != nil {
			return err
		}
		if sent {
			s.notifyCall(ctx, call)
			s.publish(call.VenueID, eventCalls, uuid.Nil)
		}
	}
	return nil
}

// RunDispatch is the every-minute job: it re-dispatches every venue and closes
// deliveries nobody tapped "served" on, so a waiter's load never clogs. An
// autoServe of zero leaves tickets open until somebody taps.
func (s *OrderService) RunDispatch(ctx context.Context, autoServe time.Duration) error {
	if err := s.redispatch(ctx, nil); err != nil {
		return err
	}
	if autoServe <= 0 {
		return nil
	}
	cutoff := time.Now().UTC().Add(-autoServe)
	overdue, err := s.orders.ListOverdueTickets(ctx, cutoff)
	if err != nil {
		return err
	}
	for _, t := range overdue {
		err := s.change(ctx, t.VenueID, t.OrderID, uuid.Nil, func(ctx context.Context, now time.Time, out *outcome) error {
			tk, err := s.orders.GetTicket(ctx, t.VenueID, t.ID)
			if err != nil {
				return err
			}
			// It may have been served or handed to somebody else meanwhile.
			if tk.Status != domain.TicketReady || tk.AssignedAt == nil || !tk.AssignedAt.Before(cutoff) {
				return nil
			}
			tk.Status, tk.ServedAt, tk.AutoServed = domain.TicketServed, &now, true
			out.changed = true
			return s.orders.UpdateTicket(ctx, tk)
		})
		if err != nil {
			log.Error().Err(err).Str("ticket", t.ID.String()).Msg("auto-serve failed")
		}
	}
	return nil
}
