package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// StationService manages a venue's service stations.
type StationService struct {
	stations repository.StationRepository
}

// NewStationService constructs a StationService.
func NewStationService(stations repository.StationRepository) *StationService {
	return &StationService{stations: stations}
}

// StationInput is the mutable shape of a station.
type StationInput struct {
	Name      string
	Kind      domain.StationKind
	SortOrder int
	Active    bool
}

func (in *StationInput) normalize() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return fmt.Errorf("%w: station name is required", domain.ErrInvalidInput)
	}
	if in.Kind == "" {
		in.Kind = domain.StationOther
	}
	if !domain.ValidStationKind(in.Kind) {
		return fmt.Errorf("%w: invalid station kind %q", domain.ErrInvalidInput, in.Kind)
	}
	return nil
}

// Create adds a station to the venue.
func (s *StationService) Create(ctx context.Context, venueID uuid.UUID, in StationInput) (*domain.Station, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	st := &domain.Station{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, Name: in.Name, Kind: in.Kind, SortOrder: in.SortOrder, Active: in.Active,
	}
	if err := s.stations.Create(ctx, st); err != nil {
		return nil, err
	}
	return st, nil
}

// List returns the venue's stations.
func (s *StationService) List(ctx context.Context, venueID uuid.UUID) ([]domain.Station, error) {
	return s.stations.ListByVenue(ctx, venueID)
}

// Update edits a station.
func (s *StationService) Update(ctx context.Context, venueID, id uuid.UUID, in StationInput) (*domain.Station, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	st, err := s.stations.GetByID(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	st.Name, st.Kind, st.SortOrder, st.Active = in.Name, in.Kind, in.SortOrder, in.Active
	if err := s.stations.Update(ctx, st); err != nil {
		return nil, err
	}
	return st, nil
}

// Delete soft-deletes a station. Items routed to it have their station cleared
// by the FK (ON DELETE SET NULL is on hard delete; here we only soft-delete, so
// items keep a dangling reference that reads resolve as "no station").
func (s *StationService) Delete(ctx context.Context, venueID, id uuid.UUID) error {
	return s.stations.SoftDelete(ctx, venueID, id)
}
