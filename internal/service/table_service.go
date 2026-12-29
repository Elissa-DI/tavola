package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/secret"
)

// TableService manages a venue's bookable spaces (tables and rooms) and their
// availability state. It is the single writer of table state, so reservations
// and (later) AI camera occupancy flow through the same mechanism.
type TableService struct {
	tables repository.TableRepository
}

// NewTableService constructs a TableService.
func NewTableService(tables repository.TableRepository) *TableService {
	return &TableService{tables: tables}
}

// TableInput is the mutable shape of a table/room.
type TableInput struct {
	Label string
	Kind  domain.TableKind
	Zone  string
	Seats int
	// Active is false for a space taken off the floor (its QR stops working).
	// Nil keeps the current value, or active on create.
	Active *bool
}

func (in *TableInput) normalize() error {
	in.Label = strings.TrimSpace(in.Label)
	if in.Label == "" {
		return fmt.Errorf("%w: label is required", domain.ErrInvalidInput)
	}
	if in.Kind == "" {
		in.Kind = domain.TableKindTable
	}
	if !domain.ValidTableKind(in.Kind) {
		return fmt.Errorf("%w: invalid kind %q (table|room)", domain.ErrInvalidInput, in.Kind)
	}
	if in.Seats < 0 {
		return fmt.Errorf("%w: seats must not be negative", domain.ErrInvalidInput)
	}
	in.Zone = strings.TrimSpace(in.Zone)
	return nil
}

// Create adds a table/room with a fresh public QR code, starting available.
func (s *TableService) Create(ctx context.Context, venueID uuid.UUID, in TableInput) (*domain.Table, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	code, err := publicCode()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	t := &domain.Table{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, Label: in.Label, Kind: in.Kind, Zone: in.Zone, Seats: in.Seats,
		PublicCode: code, State: domain.TableAvailable, Active: in.Active == nil || *in.Active,
	}
	if err := s.tables.Create(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// List returns the venue's tables/rooms.
func (s *TableService) List(ctx context.Context, venueID uuid.UUID) ([]domain.Table, error) {
	return s.tables.ListByVenue(ctx, venueID)
}

// Get returns one table/room.
func (s *TableService) Get(ctx context.Context, venueID, id uuid.UUID) (*domain.Table, error) {
	return s.tables.GetByID(ctx, venueID, id)
}

// Update edits a table/room's descriptive fields (not its state).
func (s *TableService) Update(ctx context.Context, venueID, id uuid.UUID, in TableInput) (*domain.Table, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	t, err := s.tables.GetByID(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	t.Label, t.Kind, t.Zone, t.Seats = in.Label, in.Kind, in.Zone, in.Seats
	if in.Active != nil {
		t.Active = *in.Active
	}
	if err := s.tables.Update(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// SetState changes a table's state. For a booked state an optional hold time can
// be given, after which the scheduled job reverts it to available.
func (s *TableService) SetState(ctx context.Context, venueID, id uuid.UUID, state domain.TableState, heldUntil *time.Time) (*domain.Table, error) {
	if !domain.ValidTableState(state) {
		return nil, fmt.Errorf("%w: invalid state %q", domain.ErrInvalidInput, state)
	}
	// Hold time only makes sense for a booked space; ignore it otherwise.
	if state != domain.TableBooked {
		heldUntil = nil
	} else if heldUntil != nil && heldUntil.Before(time.Now()) {
		return nil, fmt.Errorf("%w: hold time must be in the future", domain.ErrInvalidInput)
	}
	if err := s.tables.SetState(ctx, venueID, id, state, heldUntil); err != nil {
		return nil, err
	}
	return s.tables.GetByID(ctx, venueID, id)
}

// Release reverts a table/room to available immediately (clears any hold). This
// is the easy "put it back in service" action.
func (s *TableService) Release(ctx context.Context, venueID, id uuid.UUID) (*domain.Table, error) {
	if err := s.tables.SetState(ctx, venueID, id, domain.TableAvailable, nil); err != nil {
		return nil, err
	}
	return s.tables.GetByID(ctx, venueID, id)
}

// Delete soft-deletes a table/room.
func (s *TableService) Delete(ctx context.Context, venueID, id uuid.UUID) error {
	return s.tables.SoftDelete(ctx, venueID, id)
}

// ReleaseExpiredHolds reverts booked spaces whose hold has lapsed. Driven by the
// scheduler; returns the number released.
func (s *TableService) ReleaseExpiredHolds(ctx context.Context) (int, error) {
	return s.tables.ReleaseExpiredHolds(ctx, time.Now().UTC())
}

// publicCode returns a short, URL-safe, unguessable code for a table's QR.
func publicCode() (string, error) {
	return secret.Token(6) // ~12 hex chars
}
