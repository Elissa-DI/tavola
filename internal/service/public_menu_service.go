package service

import (
	"context"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// PublicMenuService serves the anonymous, read-only guest surface reached by
// scanning a table's QR: the live menu and table resolution. No authentication
// and no writes — guests may look, not change.
type PublicMenuService struct {
	venues repository.VenueRepository
	menu   repository.MenuRepository
	tables repository.TableRepository
}

// NewPublicMenuService constructs a PublicMenuService.
func NewPublicMenuService(venues repository.VenueRepository, menu repository.MenuRepository, tables repository.TableRepository) *PublicMenuService {
	return &PublicMenuService{venues: venues, menu: menu, tables: tables}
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

// LiveMenu returns the public menu for a venue by slug.
func (s *PublicMenuService) LiveMenu(ctx context.Context, slug string) (*domain.LiveMenu, error) {
	venue, err := s.activeVenue(ctx, slug)
	if err != nil {
		return nil, err
	}
	cats, err := s.menu.LiveMenu(ctx, venue.ID)
	if err != nil {
		return nil, err
	}
	return &domain.LiveMenu{VenueID: venue.ID, VenueName: venue.Name, Categories: cats}, nil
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
	venue, err := s.activeVenue(ctx, slug)
	if err != nil {
		return nil, err
	}
	t, err := s.tables.GetByPublicCode(ctx, venue.ID, code)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	if !t.Active {
		return nil, domain.ErrNotFound
	}
	return &ResolvedTable{
		VenueSlug: venue.Slug, VenueName: venue.Name,
		Label: t.Label, Kind: t.Kind, Zone: t.Zone, State: t.State,
	}, nil
}
