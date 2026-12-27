package service

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// PublicMenuService serves the anonymous guest surface reached by scanning a
// table's QR: the live menu, table resolution, and calling a waiter. Reads are
// public; the one write (call-a-waiter) creates a staff-facing alert only.
type PublicMenuService struct {
	venues   repository.VenueRepository
	menu     repository.MenuRepository
	tables   repository.TableRepository
	waiters  repository.WaiterRepository
	calls    repository.WaiterCallRepository
	notifier notification.Notifier
}

// NewPublicMenuService constructs a PublicMenuService.
func NewPublicMenuService(
	venues repository.VenueRepository,
	menu repository.MenuRepository,
	tables repository.TableRepository,
	waiters repository.WaiterRepository,
	calls repository.WaiterCallRepository,
	notifier notification.Notifier,
) *PublicMenuService {
	return &PublicMenuService{venues: venues, menu: menu, tables: tables, waiters: waiters, calls: calls, notifier: notifier}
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

// CallWaiterResult reports the outcome of a guest's call for a waiter.
type CallWaiterResult struct {
	CallID         uuid.UUID `json:"call_id"`
	WaiterNotified bool      `json:"waiter_notified"` // false when nobody is on shift
	Message        string    `json:"message"`
}

// CallWaiter raises a staff alert from a scanned table: it records the call,
// routes it through the distribution engine to the lightest-loaded available
// waiter (if any), and notifies them in-app with the table label. Unauthenticated
// — rate-limited at the edge — and it never exposes staff identities to the guest.
func (s *PublicMenuService) CallWaiter(ctx context.Context, slug, code, note string) (*CallWaiterResult, error) {
	venue, err := s.activeVenue(ctx, slug)
	if err != nil {
		return nil, err
	}
	t, err := s.tables.GetByPublicCode(ctx, venue.ID, code)
	if err != nil || !t.Active {
		return nil, domain.ErrNotFound
	}

	call := &domain.WaiterCall{
		ID: uuid.New(), VenueID: venue.ID, TableID: &t.ID, TableLabel: t.Label,
		Note: strings.TrimSpace(note), Status: domain.CallPending, CreatedAt: time.Now().UTC(),
	}
	// Route to the lightest-loaded available waiter (best-effort).
	if w, derr := s.waiters.LeastLoadedAvailable(ctx, venue.ID); derr == nil && w != nil {
		call.WaiterID = w
	}
	if err := s.calls.Create(ctx, call); err != nil {
		return nil, err
	}

	res := &CallWaiterResult{CallID: call.ID}
	if call.WaiterID != nil {
		s.notifyWaiterCall(ctx, venue.ID, *call.WaiterID, t.Label, call.Note)
		res.WaiterNotified = true
		res.Message = "A waiter has been notified and will be with you shortly."
	} else {
		res.Message = "Your request has been received; a waiter will be with you shortly."
	}
	return res, nil
}

func (s *PublicMenuService) notifyWaiterCall(ctx context.Context, venueID, waiterID uuid.UUID, tableLabel, note string) {
	if s.notifier == nil {
		return
	}
	vid := venueID
	uid := waiterID
	// Route the waiter to the call-management screen in the staff web app.
	// Recipient is staff, so no client mobile deep link.
	webLink := "/calls"
	body := "Table " + tableLabel + " is asking for a waiter."
	if note != "" {
		body = "Table " + tableLabel + ": " + note
	}
	if err := s.notifier.Notify(ctx, notification.Request{
		VenueID:  &vid,
		UserID:   &uid,
		Channels: []domain.NotificationChannel{domain.ChannelInApp},
		Subject:  "A guest is requesting a waiter",
		Body:     body,
		Template: "waiter_call",
		WebLink:  &webLink,
		Metadata: map[string]any{"table_label": tableLabel},
	}); err != nil {
		log.Warn().Err(err).Str("waiter", waiterID.String()).Msg("waiter-call notification failed")
	}
}
