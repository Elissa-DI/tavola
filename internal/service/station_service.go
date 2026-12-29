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

// List returns the venue's stations, each with its assigned staff.
func (s *StationService) List(ctx context.Context, venueID uuid.UUID) ([]domain.Station, error) {
	stations, err := s.stations.ListByVenue(ctx, venueID)
	if err != nil {
		return nil, err
	}
	staff, err := s.stations.ListStaff(ctx, venueID)
	if err != nil {
		return nil, err
	}
	for i := range stations {
		if stations[i].Staff = staff[stations[i].ID]; stations[i].Staff == nil {
			stations[i].Staff = []domain.StationStaff{}
		}
	}
	return stations, nil
}

// StaffOptions returns the people who can be assigned to a station.
func (s *StationService) StaffOptions(ctx context.Context, venueID uuid.UUID) ([]domain.StationStaff, error) {
	return s.stations.ListEligibleStaff(ctx, venueID)
}

// SetStaff replaces the people assigned to a station. An empty list hands the
// station back to everyone holding the matching Kitchen or Bar role.
func (s *StationService) SetStaff(ctx context.Context, venueID, id uuid.UUID, userIDs []uuid.UUID) ([]domain.StationStaff, error) {
	if _, err := s.stations.GetByID(ctx, venueID, id); err != nil {
		return nil, err
	}
	options, err := s.stations.ListEligibleStaff(ctx, venueID)
	if err != nil {
		return nil, err
	}
	eligible := map[uuid.UUID]domain.StationStaff{}
	for _, p := range options {
		eligible[p.ID] = p
	}
	staff := []domain.StationStaff{}
	seen := map[uuid.UUID]bool{}
	for _, uid := range userIDs {
		p, ok := eligible[uid]
		if !ok {
			// Says the same for another venue's user as for one who may not work
			// tickets, so ids of other venues are never confirmed.
			return nil, fmt.Errorf("%w: one of these people cannot work at a station. They need a role that can view stations and update orders", domain.ErrInvalidInput)
		}
		if !seen[uid] {
			seen[uid] = true
			staff = append(staff, p)
		}
	}
	ids := make([]uuid.UUID, 0, len(staff))
	for _, p := range staff {
		ids = append(ids, p.ID)
	}
	return staff, s.stations.SetStaff(ctx, venueID, id, ids)
}

// ensureIdle refuses to close a station while tickets are being prepared there:
// they would vanish from its board and never reach the guest.
func (s *StationService) ensureIdle(ctx context.Context, venueID, id uuid.UUID) error {
	busy, err := s.stations.HasLiveTickets(ctx, venueID, id)
	if err != nil {
		return err
	}
	if busy {
		return fmt.Errorf("%w: this station still has tickets to prepare. Finish or move them first", domain.ErrInvalidInput)
	}
	return nil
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
	if st.Active && !in.Active {
		if err := s.ensureIdle(ctx, venueID, id); err != nil {
			return nil, err
		}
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
	if err := s.ensureIdle(ctx, venueID, id); err != nil {
		return err
	}
	return s.stations.SoftDelete(ctx, venueID, id)
}
