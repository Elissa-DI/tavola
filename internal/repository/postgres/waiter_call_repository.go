package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// WaiterCallRepo is the Postgres implementation of repository.WaiterCallRepository.
type WaiterCallRepo struct{ *Store }

// NewWaiterCallRepo constructs a WaiterCallRepo.
func NewWaiterCallRepo(s *Store) *WaiterCallRepo { return &WaiterCallRepo{s} }

var _ repository.WaiterCallRepository = (*WaiterCallRepo)(nil)

var waiterCallSelect = `SELECT c.id, c.venue_id, c.table_id, c.table_label, c.waiter_id, c.note, c.status,
	c.created_at, c.acknowledged_at, c.resolved_at, ` + staffName("u") + `
	FROM waiter_calls c LEFT JOIN users u ON u.id = c.waiter_id `

func scanWaiterCall(s scanner) (*domain.WaiterCall, error) {
	var c domain.WaiterCall
	err := s.Scan(&c.ID, &c.VenueID, &c.TableID, &c.TableLabel, &c.WaiterID, &c.Note, &c.Status,
		&c.CreatedAt, &c.AcknowledgedAt, &c.ResolvedAt, &c.WaiterName)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *WaiterCallRepo) Create(ctx context.Context, c *domain.WaiterCall) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO waiter_calls (id, venue_id, table_id, table_label, waiter_id, note, status, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		c.ID, c.VenueID, c.TableID, c.TableLabel, c.WaiterID, c.Note, c.Status, c.CreatedAt)
	return err
}

func (r *WaiterCallRepo) GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.WaiterCall, error) {
	c, err := scanWaiterCall(r.q(ctx).QueryRow(ctx,
		waiterCallSelect+`WHERE c.venue_id=$1 AND c.id=$2`, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

func (r *WaiterCallRepo) List(ctx context.Context, venueID uuid.UUID, activeOnly bool) ([]domain.WaiterCall, error) {
	q := waiterCallSelect + `WHERE c.venue_id=$1`
	if activeOnly {
		q += ` AND c.status <> 'resolved'`
	}
	q += ` ORDER BY c.created_at DESC`
	return r.query(ctx, q, venueID)
}

func (r *WaiterCallRepo) ListForWaiter(ctx context.Context, venueID, waiterID uuid.UUID) ([]domain.WaiterCall, error) {
	return r.query(ctx,
		waiterCallSelect+`
		 WHERE c.venue_id=$1 AND c.waiter_id=$2 AND c.status <> 'resolved' ORDER BY c.created_at DESC`,
		venueID, waiterID)
}

func (r *WaiterCallRepo) query(ctx context.Context, q string, args ...any) ([]domain.WaiterCall, error) {
	rows, err := r.q(ctx).Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WaiterCall{}
	for rows.Next() {
		c, err := scanWaiterCall(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (r *WaiterCallRepo) SetStatus(ctx context.Context, venueID, id uuid.UUID, status domain.WaiterCallStatus, at time.Time) error {
	// Stamp the matching timestamp column for the new status.
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE waiter_calls SET status=$3,
			acknowledged_at = CASE WHEN $3 = 'acknowledged' THEN $4 ELSE acknowledged_at END,
			resolved_at     = CASE WHEN $3 = 'resolved'     THEN $4 ELSE resolved_at END
		WHERE venue_id=$1 AND id=$2`,
		venueID, id, string(status), at)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *WaiterCallRepo) Assign(ctx context.Context, id, waiterID uuid.UUID) (bool, error) {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE waiter_calls SET waiter_id=$2 WHERE id=$1 AND waiter_id IS NULL AND status='pending'`, id, waiterID)
	return err == nil && ct.RowsAffected() > 0, err
}

func (r *WaiterCallRepo) ReleaseOffShift(ctx context.Context, venueID *uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `
		UPDATE waiter_calls c SET waiter_id=NULL, status='pending', acknowledged_at=NULL
		WHERE c.status <> 'resolved' AND c.waiter_id IS NOT NULL AND ($1::uuid IS NULL OR c.venue_id=$1)
		  AND NOT EXISTS (`+onShiftWaiters+` AND w.venue_id=c.venue_id AND w.user_id=c.waiter_id)`, venueID)
	return err
}

func (r *WaiterCallRepo) ListWaiting(ctx context.Context, venueID *uuid.UUID, since time.Time) ([]domain.WaiterCall, error) {
	return r.query(ctx, waiterCallSelect+`
		WHERE c.status='pending' AND c.waiter_id IS NULL AND c.created_at > $2
		  AND ($1::uuid IS NULL OR c.venue_id=$1)
		ORDER BY c.created_at`, venueID, since)
}
