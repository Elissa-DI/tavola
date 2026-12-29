package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// VenueSettings are the house rules every member of staff works by.
type VenueSettings struct {
	PayTiming domain.PayTiming `json:"pay_timing"`
}

// VenueSettingsService reads and changes a venue's own rules.
type VenueSettingsService struct {
	venues repository.VenueManager
}

// NewVenueSettingsService constructs a VenueSettingsService.
func NewVenueSettingsService(venues repository.VenueManager) *VenueSettingsService {
	return &VenueSettingsService{venues: venues}
}

// Get returns the venue's rules.
func (s *VenueSettingsService) Get(ctx context.Context, venueID uuid.UUID) (*VenueSettings, error) {
	v, err := s.venues.GetByID(ctx, venueID)
	if err != nil {
		return nil, err
	}
	return &VenueSettings{PayTiming: v.PayTiming}, nil
}

// SetPayTiming changes when guests pay. Orders already placed keep their way.
func (s *VenueSettingsService) SetPayTiming(ctx context.Context, venueID uuid.UUID, t domain.PayTiming) (*VenueSettings, error) {
	if !domain.ValidPayTiming(t) {
		return nil, fmt.Errorf("%w: choose when guests pay: first, after or any", domain.ErrInvalidInput)
	}
	if err := s.venues.SetPayTiming(ctx, venueID, t); err != nil {
		return nil, err
	}
	return s.Get(ctx, venueID)
}
