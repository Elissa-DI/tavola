package postgres

import (
	"context"
	"errors"
	"time"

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

// onShiftWaiters selects everyone dispatch may use: on shift, active, and
// allowed to take orders. Kitchen and bar staff can be on shift too, but they do
// not carry plates. Callers append conditions on w (waiter_availability).
const onShiftWaiters = `
	SELECT w.user_id FROM waiter_availability w
	JOIN users u ON u.id = w.user_id AND u.deleted_at IS NULL AND u.status = 'active'
	WHERE w.available
	  AND EXISTS (SELECT 1 FROM user_roles ur
	              JOIN role_permissions rp ON rp.role_id = ur.role_id
	              WHERE ur.user_id = w.user_id AND rp.permission_code = 'orders.create')`

// leftSince matches a person who went off shift after the given moment. Somebody
// who was off shift before that is evidently at work: they just did something.
func leftSince(venue, user, moment string) string {
	return `EXISTS (SELECT 1 FROM waiter_availability a WHERE a.venue_id = ` + venue + ` AND a.user_id = ` + user + `
	                AND NOT a.available AND a.updated_at > ` + moment + `)`
}

// PickWaiter picks mate when they can still take it. Otherwise the order is:
//  1. waiters on shift, the one with the least undelivered work first: ready
//     tickets assigned to them plus table calls from the last ten minutes. Ties go
//     to placedBy, then to whoever was given something longest ago;
//  2. placedBy, on shift or not, unless they left after placedAt;
//  3. people on shift who manage stations.
func (r *WaiterRepo) PickWaiter(ctx context.Context, venueID uuid.UUID, mate, placedBy *uuid.UUID, placedAt time.Time) (*uuid.UUID, error) {
	// One pick at a time per venue, so two tickets finishing together see each
	// other's assignment. Held until the surrounding transaction ends.
	if _, err := r.q(ctx).Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtextextended('dispatch:' || $1::text, 0))`, venueID.String()); err != nil {
		return nil, err
	}
	var id uuid.UUID
	err := r.q(ctx).QueryRow(ctx, `
		SELECT c.user_id FROM (
			SELECT s.user_id, true AS on_shift FROM (`+onShiftWaiters+` AND w.venue_id = $1) s
			UNION ALL
			SELECT u.id, false FROM users u
			WHERE u.id = $3 AND u.deleted_at IS NULL AND u.status = 'active'
			  AND EXISTS (SELECT 1 FROM user_roles ur
			              JOIN role_permissions rp ON rp.role_id = ur.role_id
			              WHERE ur.user_id = u.id AND rp.permission_code = 'orders.create')
			  AND NOT EXISTS (SELECT 1 FROM waiter_availability a
			                  WHERE a.venue_id = $1 AND a.user_id = u.id AND a.available)
			  AND NOT `+leftSince("$1", "u.id", "$4")+`
		) c
		LEFT JOIN LATERAL (
			SELECT count(*) FILTER (WHERE t.status = 'ready') AS load, max(t.assigned_at) AS last_at
			FROM tickets t WHERE t.assigned_waiter_id = c.user_id AND t.venue_id = $1
		) t ON true
		LEFT JOIN LATERAL (
			SELECT count(*) AS load FROM waiter_calls k
			WHERE k.waiter_id = c.user_id AND k.venue_id = $1 AND k.status <> 'resolved'
			  AND k.created_at > now() - interval '10 minutes'
		) k ON true
		CROSS JOIN LATERAL (
			SELECT EXISTS (SELECT 1 FROM user_roles ur
			               JOIN role_permissions rp ON rp.role_id = ur.role_id
			               WHERE ur.user_id = c.user_id AND rp.permission_code = 'stations.manage') AS manages
		) m
		ORDER BY (c.user_id = $2) DESC NULLS LAST,
			CASE WHEN c.on_shift AND NOT m.manages THEN 1 WHEN c.user_id = $3 THEN 2 ELSE 3 END,
			t.load + k.load, (c.user_id = $3) DESC NULLS LAST,
			t.last_at NULLS FIRST, c.user_id
		LIMIT 1`, venueID, mate, placedBy, placedAt).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &id, nil
}
