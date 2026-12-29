package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/notification"
)

// VenueEvents pushes a live frame to a venue's connected staff who hold a
// permission. The realtime hub implements it.
type VenueEvents interface {
	BroadcastVenue(venueID uuid.UUID, permission string, payload []byte)
}

// Live event types. They carry no data beyond an id: clients refetch through the
// normal, permission-checked endpoints.
const (
	eventOrders = "orders.changed"
	eventCalls  = "calls.changed"
)

func (s *OrderService) publish(venueID uuid.UUID, event string, orderID uuid.UUID) {
	if s.events == nil {
		return
	}
	data := map[string]string{}
	if orderID != uuid.Nil {
		data["order_id"] = orderID.String()
	}
	payload, err := json.Marshal(map[string]any{"type": event, "data": data})
	if err != nil {
		return
	}
	s.events.BroadcastVenue(venueID, domain.PermOrdersView, payload)
}

// InvoicePaid makes a settled order refresh on every open screen. An order that
// had to be paid first was released by this payment, so its stations hear of it.
func (s *OrderService) InvoicePaid(ctx context.Context, venueID uuid.UUID, inv *domain.Invoice) {
	if inv == nil || inv.OrderID == nil {
		return
	}
	order, err := s.Get(ctx, venueID, *inv.OrderID)
	if err != nil {
		log.Warn().Err(err).Msg("could not load a paid order")
	} else if order.PayFirst && !order.Status.IsTerminal() {
		s.notifyPlaced(ctx, order)
	}
	s.publish(venueID, eventOrders, *inv.OrderID)
}

// PaidObservers fans InvoicePaid out to several observers.
type PaidObservers []InvoicePaidObserver

// InvoicePaid implements InvoicePaidObserver.
func (o PaidObservers) InvoicePaid(ctx context.Context, venueID uuid.UUID, inv *domain.Invoice) {
	for _, observer := range o {
		observer.InvoicePaid(ctx, venueID, inv)
	}
}

// --- wording ---

// orderPlace says where an order goes: "Table 4", "Patio", "Takeaway for Sam".
func orderPlace(tableLabel string, t domain.OrderType, guest string) string {
	if tableLabel != "" {
		return tablePlace(tableLabel)
	}
	place := "Takeaway"
	if t == domain.OrderRemote {
		place = "Coming later"
	}
	if guest != "" {
		place += " for " + guest
	}
	return place
}

// tablePlace turns "4" or "T4" into "Table 4"; a named space stands alone.
func tablePlace(label string) string {
	label = strings.TrimSpace(label)
	run := 0
	for _, r := range label {
		if !unicode.IsLetter(r) {
			run = 0
			continue
		}
		if run++; run == 3 {
			return label
		}
	}
	return strings.TrimSpace("Table " + label)
}

func stationLabel(t domain.Ticket) string {
	if t.StationName == "" {
		return "No station"
	}
	return t.StationName
}

func ticketSummary(t domain.Ticket) string {
	const most = 4
	parts := make([]string, 0, most+1)
	for i, it := range t.Items {
		if i == most {
			parts = append(parts, fmt.Sprintf("and %d more", len(t.Items)-most))
			break
		}
		parts = append(parts, fmt.Sprintf("%dx %s", it.Quantity, it.NameSnapshot))
	}
	return strings.Join(parts, ", ")
}

func stationList(tickets []domain.Ticket) string {
	names := make([]string, 0, len(tickets))
	for _, t := range tickets {
		names = append(names, stationLabel(t))
	}
	return strings.Join(names, " and ")
}

// --- delivery ---

func (s *OrderService) tell(ctx context.Context, venueID, userID uuid.UUID, template, title, body, link string, meta map[string]any) {
	if s.notifier == nil {
		return
	}
	// The change is committed; a client that hung up must not cost the kitchen
	// its notification.
	if err := s.notifier.Notify(context.WithoutCancel(ctx), notification.Request{
		VenueID: &venueID, UserID: &userID,
		Channels: []domain.NotificationChannel{domain.ChannelInApp},
		Subject:  title, Body: body, Template: template, WebLink: &link, Metadata: meta,
	}); err != nil {
		log.Warn().Err(err).Str("user", userID.String()).Str("template", template).Msg("order notification failed")
	}
}

func (s *OrderService) managers(ctx context.Context, venueID uuid.UUID) []uuid.UUID {
	ids, err := s.stations.Managers(ctx, venueID)
	if err != nil {
		log.Warn().Err(err).Msg("could not load managers to notify")
	}
	return ids
}

// notifyPlaced tells each station's staff about a new order.
func (s *OrderService) notifyPlaced(ctx context.Context, o *domain.Order) {
	s.notifyStations(ctx, o.VenueID, orderPlace(o.TableLabel, o.Type, o.GuestName), o.Tickets)
}

// notifyPaymentDue asks for the payment an order waits for. Somebody who placed
// it and may take payments already has the button in front of them. Otherwise
// cashiers hear of it, and managers only where nobody else handles money.
func (s *OrderService) notifyPaymentDue(ctx context.Context, o *domain.Order) {
	ctx = context.WithoutCancel(ctx)
	takers, err := s.stations.PaymentTakers(ctx, o.VenueID)
	if err != nil {
		log.Warn().Err(err).Msg("could not load who takes payments")
		return
	}
	body := fmt.Sprintf("Order %s is prepared as soon as it is paid.", domain.OrderCode(o.ID))
	for _, id := range paymentAudience(takers, o.CreatedBy) {
		s.tell(ctx, o.VenueID, id, "payment_due", "Take payment: "+orderPlace(o.TableLabel, o.Type, o.GuestName),
			body, "/orders/"+o.ID.String(), map[string]any{"order_id": o.ID.String()})
	}
}

// paymentAudience picks from the people who may take payments; the value says
// whether they also run the floor.
func paymentAudience(takers map[uuid.UUID]bool, placedBy *uuid.UUID) []uuid.UUID {
	if placedBy != nil {
		if _, can := takers[*placedBy]; can {
			return nil
		}
	}
	var cashiers, managers []uuid.UUID
	for id, manages := range takers {
		if manages {
			managers = append(managers, id)
		} else {
			cashiers = append(cashiers, id)
		}
	}
	if len(cashiers) > 0 {
		return cashiers
	}
	return managers
}

// newTicketKind lets the bar and the kitchen sound different. Somebody who got
// food as well as drinks hears the kitchen.
func newTicketKind(tickets []domain.Ticket) string {
	for _, t := range tickets {
		if t.StationKind != domain.StationBar {
			return "ticket_new"
		}
	}
	return "ticket_new_bar"
}

// notifyStations tells the people who work each ticket's station that it is
// there. Somebody who works two of the stations gets one message. A ticket
// nobody would hear about goes to the managers.
func (s *OrderService) notifyStations(ctx context.Context, venueID uuid.UUID, place string, tickets []domain.Ticket) {
	ctx = context.WithoutCancel(ctx)
	byUser := map[uuid.UUID][]domain.Ticket{}
	var people []uuid.UUID
	var orphans []domain.Ticket
	for _, t := range tickets {
		var workers []uuid.UUID
		if t.StationID != nil {
			var err error
			if workers, err = s.stations.WorkersFor(ctx, venueID, *t.StationID); err != nil {
				log.Warn().Err(err).Msg("could not load station staff to notify")
			}
		}
		if len(workers) == 0 {
			orphans = append(orphans, t)
			continue
		}
		for _, w := range workers {
			if byUser[w] == nil {
				people = append(people, w)
			}
			byUser[w] = append(byUser[w], t)
		}
	}
	for _, w := range people {
		var lines []string
		for _, t := range byUser[w] {
			line := ticketSummary(t)
			if len(byUser[w]) > 1 {
				line = stationLabel(t) + ": " + line
			}
			if t.ServeTiming == domain.ServeWithOrder {
				line += " (goes out with the food)"
			}
			lines = append(lines, line)
		}
		s.tell(ctx, venueID, w, newTicketKind(byUser[w]), "New order: "+place, strings.Join(lines, ". "), "/board",
			map[string]any{"order_id": byUser[w][0].OrderID.String()})
	}
	if len(orphans) == 0 {
		return
	}
	title, body := "Nobody is at the "+stationList(orphans)+" station", "%s is waiting: %s. Assign staff to the station, or prepare it yourself."
	if orphans[0].StationID == nil {
		title, body = "An order needs a station", "%s: %s. Choose where it is prepared."
	}
	var lines []string
	for _, t := range orphans {
		lines = append(lines, ticketSummary(t))
	}
	link := "/orders/" + orphans[0].OrderID.String()
	for _, m := range s.managers(ctx, venueID) {
		s.tell(ctx, venueID, m, "ticket_unstaffed", title, fmt.Sprintf(body, place, strings.Join(lines, ", ")), link,
			map[string]any{"order_id": orphans[0].OrderID.String()})
	}
}

// notifyOutcome tells everyone a change concerns, each person at most once per
// event: the assigned waiter hears "collect", so if they also placed the order
// they do not hear "ready" as well, and nobody is told about their own tap.
func (s *OrderService) notifyOutcome(ctx context.Context, venueID, orderID, actorID uuid.UUID, out *outcome) {
	if len(out.started)+len(out.ready)+len(out.cancelled)+len(out.assigned)+len(out.waiting) == 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	order, err := s.Get(ctx, venueID, orderID)
	if err != nil {
		log.Warn().Err(err).Msg("could not load an order to notify about")
		return
	}
	place := orderPlace(order.TableLabel, order.Type, order.GuestName)
	link := "/orders/" + order.ID.String()
	meta := map[string]any{"order_id": order.ID.String()}
	byID := map[uuid.UUID]domain.Ticket{}
	for _, t := range order.Tickets {
		byID[t.ID] = t
	}
	pick := func(ids []uuid.UUID) (tickets []domain.Ticket) {
		for _, id := range ids {
			tickets = append(tickets, byID[id])
		}
		return tickets
	}

	// Waiters: one message per person, even when they collect from two stations.
	collecting := map[uuid.UUID][]domain.Ticket{}
	var waiters []uuid.UUID
	for _, t := range pick(out.assigned) {
		if t.AssignedWaiterID == nil {
			continue
		}
		if collecting[*t.AssignedWaiterID] == nil {
			waiters = append(waiters, *t.AssignedWaiterID)
		}
		collecting[*t.AssignedWaiterID] = append(collecting[*t.AssignedWaiterID], t)
	}
	for _, w := range waiters {
		var lines []string
		for _, t := range collecting[w] {
			lines = append(lines, ticketSummary(t))
		}
		s.tell(ctx, venueID, w, "ticket_assigned", "Deliver to "+place,
			"Collect from "+stationList(collecting[w])+": "+strings.Join(lines, ", "), link, meta)
	}

	// Managers, when there is no one to send.
	if waiting := pick(out.waiting); len(waiting) > 0 {
		body := place + " is ready at " + stationList(waiting) + " and nobody is on shift to take it."
		for _, m := range s.managers(ctx, venueID) {
			s.tell(ctx, venueID, m, "ticket_waiting", "No waiter on shift", body, link, meta)
		}
	}

	// Whoever placed the order. Guests are told further down.
	if order.CreatedBy != nil && *order.CreatedBy != actorID {
		placer := *order.CreatedBy
		for _, t := range pick(out.started) {
			s.tell(ctx, venueID, placer, "ticket_preparing", "Being prepared: "+place,
				stationLabel(t)+" started on "+ticketSummary(t), link, meta)
		}
		for _, t := range pick(out.ready) {
			if t.AssignedWaiterID != nil && *t.AssignedWaiterID == placer {
				continue
			}
			body := ticketSummary(t) + " is ready at " + stationLabel(t) + "."
			switch {
			case t.AssignedWaiterID != nil:
				body += " " + t.AssignedWaiterName + " is bringing it."
			case t.Held():
				body += " It goes out with the rest of the order."
			}
			s.tell(ctx, venueID, placer, "ticket_ready", "Ready: "+place, body, link, meta)
		}
	}

	s.notifyCancelled(ctx, order, actorID, place, out.cancelled)

	if s.guests != nil && order.Source == domain.SourceGuest {
		cancelled := make([]uuid.UUID, 0, len(out.cancelled))
		for _, c := range out.cancelled {
			cancelled = append(cancelled, c.id)
		}
		s.guests.OrderNews(GuestNews{
			OrderID: order.ID, Started: pick(out.started), Out: pick(out.assigned), Cancelled: pick(cancelled),
			AllCancelled: len(cancelled) > 0 && order.Status == domain.OrderCancelled,
		})
	}
}

// notifyCancelled stops people who were working on, or carrying, a ticket.
func (s *OrderService) notifyCancelled(ctx context.Context, order *domain.Order, actorID uuid.UUID, place string, cancelled []cancelledTicket) {
	told := map[uuid.UUID]bool{actorID: true}
	send := func(user uuid.UUID, t domain.Ticket, link string) {
		if told[user] {
			return
		}
		told[user] = true
		s.tell(ctx, order.VenueID, user, "ticket_cancelled", "Cancelled: "+place,
			"Stop working on "+ticketSummary(t)+".", link, map[string]any{"order_id": order.ID.String()})
	}
	for _, c := range cancelled {
		for _, t := range order.Tickets {
			if t.ID != c.id {
				continue
			}
			if c.was != domain.TicketReady && t.StationID != nil {
				workers, err := s.stations.WorkersFor(ctx, order.VenueID, *t.StationID)
				if err != nil {
					log.Warn().Err(err).Msg("could not load station staff to notify")
				}
				for _, w := range workers {
					send(w, t, "/board")
				}
			}
			if t.AssignedWaiterID != nil {
				send(*t.AssignedWaiterID, t, "/orders/"+order.ID.String())
			}
			if order.CreatedBy != nil {
				send(*order.CreatedBy, t, "/orders/"+order.ID.String())
			}
		}
	}
}

func callBody(call *domain.WaiterCall) string {
	if call.Note != "" {
		return call.Note
	}
	return "The guests are asking for a waiter."
}

func (s *OrderService) notifyCall(ctx context.Context, call *domain.WaiterCall) {
	s.tell(ctx, call.VenueID, *call.WaiterID, "waiter_call", tablePlace(call.TableLabel)+" is calling",
		callBody(call), "/calls", map[string]any{"table_label": call.TableLabel, "call_id": call.ID.String()})
}

func (s *OrderService) notifyCallWaiting(ctx context.Context, call *domain.WaiterCall) {
	for _, m := range s.managers(ctx, call.VenueID) {
		s.tell(ctx, call.VenueID, m, "waiter_call_waiting", tablePlace(call.TableLabel)+" is calling and nobody is on shift",
			callBody(call), "/calls", map[string]any{"table_label": call.TableLabel, "call_id": call.ID.String()})
	}
}
