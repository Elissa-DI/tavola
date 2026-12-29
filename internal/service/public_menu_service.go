package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// PublicMenuService serves the anonymous guest surface reached by scanning a
// table's QR: the live menu, table resolution, calling a waiter, and ordering
// (see public_order_service.go). Nothing it returns names staff or exposes ids
// beyond those of the dishes a guest can order.
type PublicMenuService struct {
	venues repository.VenueRepository
	menu   repository.MenuRepository
	tables repository.TableRepository
	repo   repository.OrderRepository
	orders *OrderService
}

// NewPublicMenuService constructs a PublicMenuService.
func NewPublicMenuService(
	venues repository.VenueRepository,
	menu repository.MenuRepository,
	tables repository.TableRepository,
	repo repository.OrderRepository,
	orders *OrderService,
) *PublicMenuService {
	return &PublicMenuService{venues: venues, menu: menu, tables: tables, repo: repo, orders: orders}
}

// activeVenue resolves a venue by slug and rejects suspended/closed ones so the
// public surface is only live for operating venues.
func (s *PublicMenuService) activeVenue(ctx context.Context, slug string) (*domain.Venue, error) {
	venue, err := s.venues.GetBySlug(ctx, slug)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	if venue.Status != domain.VenueActive {
		return nil, domain.ErrNotFound
	}
	return venue, nil
}

// activeTable resolves a scanned code. Unknown and switched-off tables look the same.
func (s *PublicMenuService) activeTable(ctx context.Context, slug, code string) (*domain.Venue, *domain.Table, error) {
	venue, err := s.activeVenue(ctx, slug)
	if err != nil {
		return nil, nil, err
	}
	t, err := s.tables.GetByPublicCode(ctx, venue.ID, code)
	if err != nil || !t.Active {
		return nil, nil, domain.ErrNotFound
	}
	return venue, t, nil
}

// PublicMenu is the guest's view of a live menu, without internal routing data.
type PublicMenu struct {
	VenueName  string           `json:"venue_name"`
	PayTiming  domain.PayTiming `json:"pay_timing"` // told before ordering
	Categories []PublicCategory `json:"categories"`
}

// PublicCategory is one section of the guest menu.
type PublicCategory struct {
	ID          uuid.UUID    `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Items       []PublicDish `json:"items"`
}

// PublicDish is one dish as a guest sees it.
type PublicDish struct {
	ID             uuid.UUID                  `json:"id"`
	Name           string                     `json:"name"`
	Description    string                     `json:"description"`
	PriceCents     int64                      `json:"price_cents"`
	Currency       string                     `json:"currency"`
	DietaryTags    []string                   `json:"dietary_tags"`
	Allergens      []string                   `json:"allergens"`
	ImageURL       string                     `json:"image_url"`
	PrepMinutes    int                        `json:"prep_minutes"`
	Available      bool                       `json:"available"`
	Variants       []domain.MenuVariant       `json:"variants,omitempty"`
	ModifierGroups []domain.MenuModifierGroup `json:"modifier_groups,omitempty"`
}

// LiveMenu returns the public menu for a venue by slug.
func (s *PublicMenuService) LiveMenu(ctx context.Context, slug string) (*PublicMenu, error) {
	venue, err := s.activeVenue(ctx, slug)
	if err != nil {
		return nil, err
	}
	cats, err := s.menu.LiveMenu(ctx, venue.ID)
	if err != nil {
		return nil, err
	}
	out := &PublicMenu{VenueName: venue.Name, PayTiming: venue.PayTiming, Categories: make([]PublicCategory, 0, len(cats))}
	for _, c := range cats {
		view := PublicCategory{ID: c.ID, Name: c.Name, Description: c.Description, Items: make([]PublicDish, 0, len(c.Items))}
		for _, i := range c.Items {
			view.Items = append(view.Items, PublicDish{
				ID: i.ID, Name: i.Name, Description: i.Description, PriceCents: i.PriceCents, Currency: i.Currency,
				DietaryTags: i.DietaryTags, Allergens: i.Allergens, ImageURL: i.ImageURL, PrepMinutes: i.PrepMinutes,
				Available: i.Available, Variants: i.Variants, ModifierGroups: i.ModifierGroups,
			})
		}
		out.Categories = append(out.Categories, view)
	}
	return out, nil
}

// ResolvedTable is what a guest gets when scanning a table/room QR: enough to
// show where they are and load the venue's menu. No internal ids are exposed.
type ResolvedTable struct {
	VenueSlug string            `json:"venue_slug"`
	VenueName string            `json:"venue_name"`
	Label     string            `json:"label"`
	Kind      domain.TableKind  `json:"kind"`
	Zone      string            `json:"zone"`
	State     domain.TableState `json:"state"`
}

// ResolveTable maps a QR's venue slug + public code to a table/room.
func (s *PublicMenuService) ResolveTable(ctx context.Context, slug, code string) (*ResolvedTable, error) {
	venue, t, err := s.activeTable(ctx, slug, code)
	if err != nil {
		return nil, err
	}
	return &ResolvedTable{
		VenueSlug: venue.Slug, VenueName: venue.Name,
		Label: t.Label, Kind: t.Kind, Zone: t.Zone, State: t.State,
	}, nil
}

// CallWaiterResult reports the outcome of a guest's call for a waiter.
type CallWaiterResult struct {
	WaiterNotified bool   `json:"waiter_notified"` // false when nobody is on shift
	Message        string `json:"message"`
}

// CallWaiter raises a staff alert from a scanned table. It is unauthenticated,
// rate-limited at the edge, and never names the waiter to the guest.
func (s *PublicMenuService) CallWaiter(ctx context.Context, slug, code, note string) (*CallWaiterResult, error) {
	venue, t, err := s.activeTable(ctx, slug, code)
	if err != nil {
		return nil, err
	}
	sent, err := s.orders.RaiseCall(ctx, venue.ID, t, note)
	if err != nil {
		return nil, err
	}
	res := &CallWaiterResult{WaiterNotified: sent, Message: "Your request has been received; a waiter will be with you shortly."}
	if sent {
		res.Message = "A waiter has been notified and will be with you shortly."
	}
	return res, nil
}
