package service

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// GuestNotifier takes news for the guest who placed an order. PushService
// implements it.
type GuestNotifier interface {
	OrderNews(news GuestNews)
}

// GuestNews is what one change did to an order a guest placed.
type GuestNews struct {
	OrderID   uuid.UUID
	Started   []domain.Ticket
	Out       []domain.Ticket // a waiter is bringing them
	Cancelled []domain.Ticket
	// AllCancelled is set when nothing of the order is left.
	AllCancelled bool
}

func (s *PushService) guestMessages(ctx context.Context, news GuestNews) ([]domain.PushMessage, error) {
	if len(news.Out) > 0 {
		ids := make([]uuid.UUID, 0, len(news.Out))
		for _, t := range news.Out {
			ids = append(ids, t.ID)
		}
		fresh, err := s.devices.ClaimOutNews(ctx, ids)
		if err != nil {
			return nil, err
		}
		news.Out = slices.DeleteFunc(slices.Clone(news.Out), func(t domain.Ticket) bool {
			return !slices.Contains(fresh, t.ID)
		})
	}
	title, body := news.text()
	if title == "" {
		return nil, nil
	}
	to, err := s.devices.GuestTarget(ctx, news.OrderID)
	if err != nil {
		return nil, err
	}
	return pushTo(to.Tokens, title, body, domain.PushChannelOrder, map[string]string{
		"kind": "guest_order", "mobile_link": guestLink(to.VenueSlug, to.PublicToken),
	}), nil
}

// guestLink opens the tracking page of an order in the mobile app.
func guestLink(slug, publicToken string) string { return "tavola://track/" + slug + "/" + publicToken }

// text puts one change into one message, the most important part first. It names
// dishes, never staff.
func (n GuestNews) text() (title, body string) {
	if n.AllCancelled {
		return "Your order was cancelled", "Please ask a member of staff if you did not expect this."
	}
	var lines []string
	add := func(tickets []domain.Ticket, one, many string) {
		if len(tickets) == 0 {
			return
		}
		what, plural := guestParts(tickets)
		verb := one
		if plural {
			verb = many
		}
		if title == "" {
			title, body = "Your "+what+" "+verb, ticketsSummary(tickets)
			return
		}
		lines = append(lines, "Your "+what+" "+verb+".")
	}
	add(n.Cancelled, "was cancelled", "were cancelled")
	add(n.Out, "is on its way", "are on their way")
	add(n.Started, "is being prepared", "are being prepared")
	if len(lines) > 0 {
		body = strings.Join(lines, " ")
	}
	return title, body
}

func ticketsSummary(tickets []domain.Ticket) string {
	parts := make([]string, 0, len(tickets))
	for _, t := range tickets {
		parts = append(parts, ticketSummary(t))
	}
	return strings.Join(parts, ", ")
}

// guestParts names tickets the way the tracking page does, and says whether the
// result is plural.
func guestParts(tickets []domain.Ticket) (string, bool) {
	var names []string
	for _, t := range tickets {
		name := "order"
		switch t.StationKind {
		case domain.StationKitchen:
			name = "food"
		case domain.StationBar:
			name = "drinks"
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if slices.Contains(names, "order") {
		return "order", false
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(b, a) }) // food, then drinks
	return strings.Join(names, " and "), len(names) > 1 || names[0] == "drinks"
}
