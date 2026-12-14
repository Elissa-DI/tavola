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

const waiterCallCols = `id, venue_id, table_id, table_label, waiter_id, note, status,
	created_at, acknowledged_at, resolved_at`

func scanWaiterCall(s scanner) (*domain.WaiterCall, error) {
	var c domain.WaiterCall
	err := s.Scan(&c.ID, &c.VenueID, &c.TableID, &c.TableLabel, &c.WaiterID, &c.Note, &c.Status,
		&c.CreatedAt, &c.AcknowledgedAt, &c.ResolvedAt)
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
		`SELECT `+waiterCallCols+` FROM waiter_calls WHERE venue_id=$1 AND id=$2`, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

func (r *WaiterCallRepo) List(ctx context.Context, venueID uuid.UUID, activeOnly bool) ([]domain.WaiterCall, error) {
	q := `SELECT ` + waiterCallCols + ` FROM waiter_calls WHERE venue_id=$1`
	if activeOnly {
		q += ` AND status <> 'resolved'`
	}
	q += ` ORDER BY created_at DESC`
	return r.query(ctx, q, venueID)
}

func (r *WaiterCallRepo) ListForWaiter(ctx context.Context, venueID, waiterID uuid.UUID) ([]domain.WaiterCall, error) {
	return r.query(ctx,
		`SELECT `+waiterCallCols+` FROM waiter_calls
		 WHERE venue_id=$1 AND waiter_id=$2 AND status <> 'resolved' ORDER BY created_at DESC`,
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
