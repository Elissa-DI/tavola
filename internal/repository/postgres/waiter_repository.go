package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/repository"
)

// WaiterRepo is the Postgres implementation of repository.WaiterRepository.
type WaiterRepo struct{ *Store }

// NewWaiterRepo constructs a WaiterRepo.
func NewWaiterRepo(s *Store) *WaiterRepo { return &WaiterRepo{s} }

var _ repository.WaiterRepository = (*WaiterRepo)(nil)

func (r *WaiterRepo) SetAvailability(ctx context.Context, venueID, userID uuid.UUID, available bool) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO waiter_availability (venue_id, user_id, available, updated_at)
		VALUES ($1,$2,$3,now())
		ON CONFLICT (venue_id, user_id) DO UPDATE SET available=EXCLUDED.available, updated_at=now()`,
		venueID, userID, available)
	return err
}

func (r *WaiterRepo) GetAvailability(ctx context.Context, venueID, userID uuid.UUID) (bool, error) {
	var available bool
	err := r.q(ctx).QueryRow(ctx,
		`SELECT available FROM waiter_availability WHERE venue_id=$1 AND user_id=$2`, venueID, userID).Scan(&available)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil // never toggled = unavailable
		}
		return false, err
	}
	return available, nil
}

// LeastLoadedAvailable picks the available waiter with the fewest active tickets
// (assigned and not yet served/cancelled). Ties break by who was updated least
// recently, spreading work. Returns nil when nobody is available.
func (r *WaiterRepo) LeastLoadedAvailable(ctx context.Context, venueID uuid.UUID) (*uuid.UUID, error) {
	var id uuid.UUID
	err := r.q(ctx).QueryRow(ctx, `
		SELECT w.user_id
		FROM waiter_availability w
		JOIN users u ON u.id = w.user_id AND u.deleted_at IS NULL AND u.status = 'active'
		LEFT JOIN tickets t
		  ON t.assigned_waiter_id = w.user_id
		 AND t.venue_id = w.venue_id
		 AND t.status IN ('queued','preparing','ready')
		WHERE w.venue_id = $1 AND w.available = true
		GROUP BY w.user_id, w.updated_at
		ORDER BY COUNT(t.id) ASC, w.updated_at ASC
		LIMIT 1`, venueID).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &id, nil
}
