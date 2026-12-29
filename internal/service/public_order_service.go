package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// maxUnstartedGuestOrders caps how many orders one table can have waiting before
// staff touch any of them. The page is open to anyone holding the QR link, so
// this is what keeps a prankster from flooding the kitchen.
const maxUnstartedGuestOrders = 8

// GuestOrderInput is an order placed from a table's QR page. Prices never come
// from the guest; they are read from the menu.
type GuestOrderInput struct {
	Name         string
	Phone        string
	Notes        string
	DrinksTiming domain.ServeTiming
	ClientKey    string
	Lines        []OrderLineInput
}

// TrackedOrder is what a guest sees of an order: no ids, no staff, no reasons.
type TrackedOrder struct {
	Token         string             `json:"token"`
	Code          string             `json:"code"`
	Status        domain.OrderStatus `json:"status"`
	VenueName     string             `json:"venue_name"`
	TableLabel    string             `json:"table_label"`
	GuestName     string             `json:"guest_name"`
	Notes         string             `json:"notes"`
	Currency      string             `json:"currency"`
	SubtotalCents int64              `json:"subtotal_cents"`
	DrinksTiming  domain.ServeTiming `json:"drinks_timing"`
	PlacedAt      time.Time          `json:"placed_at"`
	Parts         []TrackedPart      `json:"parts"`
	// AwaitingPayment means nothing is prepared until the guest has paid.
	AwaitingPayment bool `json:"awaiting_payment"`
	// MobileLink opens the same page in the guest app.
	MobileLink string `json:"mobile_link"`
}

// TrackedPart is the share of an order one station prepares.
type TrackedPart struct {
	Name   string        `json:"name"`
	Status string        `json:"status"` // received, preparing, ready, on_the_way, served, cancelled
	Items  []TrackedItem `json:"items"`
}

// TrackedItem is one line of a tracked order.
type TrackedItem struct {
	Name           string   `json:"name"`
	VariantName    string   `json:"variant_name,omitempty"`
	Quantity       int      `json:"quantity"`
	Modifiers      []string `json:"modifiers"`
	Notes          string   `json:"notes,omitempty"`
	LineTotalCents int64    `json:"line_total_cents"`
}

// PlaceOrder places a guest's order for the table they scanned.
func (s *PublicMenuService) PlaceOrder(ctx context.Context, slug, code string, in GuestOrderInput) (*TrackedOrder, error) {
	venue, table, err := s.activeTable(ctx, slug, code)
	if err != nil {
		return nil, err
	}
	if table.State == domain.TableOutOfService {
		return nil, fmt.Errorf("%w: this table is not taking orders right now. Please ask a member of staff", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, fmt.Errorf("%w: tell us your name so we can bring it to the right person", domain.ErrInvalidInput)
	}
	create := CreateOrderInput{
		Type: domain.OrderDineIn, TableID: &table.ID, GuestName: in.Name, GuestPhone: in.Phone, Notes: in.Notes,
		DrinksTiming: in.DrinksTiming, Lines: in.Lines, Source: domain.SourceGuest, ClientKey: in.ClientKey,
	}
	// A retry of an order that went through must not be refused by the cap.
	if in.ClientKey != "" {
		if prev, err := s.orders.replay(ctx, venue.ID, create); prev != nil || err != nil {
			if err != nil {
				return nil, err
			}
			return trackOrder(venue, prev), nil
		}
	}
	waiting, err := s.repo.CountUnstartedGuestOrders(ctx, venue.ID, table.ID)
	if err != nil {
		return nil, err
	}
	if waiting >= maxUnstartedGuestOrders {
		return nil, fmt.Errorf("%w: this table already has several orders waiting. Please ask a member of staff", domain.ErrInvalidInput)
	}
	order, err := s.orders.Create(ctx, venue.ID, create)
	if err != nil {
		return nil, err
	}
	return trackOrder(venue, order), nil
}

// TrackOrder returns an order to whoever holds its unguessable token.
func (s *PublicMenuService) TrackOrder(ctx context.Context, slug, token string) (*TrackedOrder, error) {
	venue, err := s.activeVenue(ctx, slug)
	if err != nil {
		return nil, err
	}
	order, err := s.repo.GetOrderByPublicToken(ctx, venue.ID, token)
	if err != nil {
		return nil, err
	}
	if err := s.orders.loadTickets(ctx, order); err != nil {
		return nil, err
	}
	return trackOrder(venue, order), nil
}

func trackOrder(venue *domain.Venue, o *domain.Order) *TrackedOrder {
	out := &TrackedOrder{
		Token: o.PublicToken, Code: domain.OrderCode(o.ID), Status: o.Status, VenueName: venue.Name,
		TableLabel: o.TableLabel, GuestName: o.GuestName, Notes: o.Notes, Currency: o.Currency,
		SubtotalCents: o.SubtotalCents, DrinksTiming: o.DrinksTiming, PlacedAt: o.PlacedAt,
		Parts: []TrackedPart{}, MobileLink: guestLink(venue.Slug, o.PublicToken), AwaitingPayment: o.AwaitingPayment(),
	}
	for _, t := range o.Tickets {
		part := TrackedPart{Name: partName(t), Status: partStatus(t), Items: []TrackedItem{}}
		for _, i := range t.Items {
			item := TrackedItem{Name: i.NameSnapshot, VariantName: i.VariantName, Quantity: i.Quantity,
				Notes: i.Notes, LineTotalCents: i.LineTotalCents, Modifiers: []string{}}
			for _, m := range i.Modifiers {
				item.Modifiers = append(item.Modifiers, m.Name)
			}
			part.Items = append(part.Items, item)
		}
		out.Parts = append(out.Parts, part)
	}
	return out
}

func partName(t domain.Ticket) string {
	switch t.StationKind {
	case domain.StationKitchen:
		return "Food"
	case domain.StationBar:
		return "Drinks"
	default:
		return "Your order"
	}
}

func partStatus(t domain.Ticket) string {
	switch {
	case t.Status == domain.TicketQueued:
		return "received"
	case t.Status == domain.TicketReady && t.AssignedWaiterID != nil:
		return "on_the_way"
	default:
		return string(t.Status)
	}
}
