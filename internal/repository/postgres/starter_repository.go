package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// StarterRepo is the Postgres implementation of repository.StarterRepository.
type StarterRepo struct{ *Store }

// NewStarterRepo constructs a StarterRepo.
func NewStarterRepo(s *Store) *StarterRepo { return &StarterRepo{s} }

var _ repository.StarterRepository = (*StarterRepo)(nil)

func (r *StarterRepo) Count(ctx context.Context, venueID uuid.UUID, kind domain.StarterKind) (int, error) {
	var table string
	switch kind {
	case domain.StarterMenuCategories:
		table = "menu_categories"
	case domain.StarterStations:
		table = "stations"
	case domain.StarterTables:
		table = "tables"
	default:
		return 0, fmt.Errorf("starter: unknown kind %q", kind)
	}
	var n int
	err := r.q(ctx).QueryRow(ctx,
		`SELECT count(*) FROM `+table+` WHERE venue_id=$1 AND deleted_at IS NULL`, venueID).Scan(&n)
	return n, err
}

func (r *StarterRepo) LockVenue(ctx context.Context, venueID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `SELECT 1 FROM venues WHERE id=$1 FOR UPDATE`, venueID)
	return err
}
