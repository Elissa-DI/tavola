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

// TableRepo is the Postgres implementation of repository.TableRepository.
type TableRepo struct{ *Store }

// NewTableRepo constructs a TableRepo.
func NewTableRepo(s *Store) *TableRepo { return &TableRepo{s} }

var _ repository.TableRepository = (*TableRepo)(nil)

const tableCols = `id, venue_id, label, kind, zone, seats, public_code, state, held_until, active, created_at, updated_at, deleted_at`

func scanTable(s scanner) (*domain.Table, error) {
	var t domain.Table
	err := s.Scan(&t.ID, &t.VenueID, &t.Label, &t.Kind, &t.Zone, &t.Seats, &t.PublicCode,
		&t.State, &t.HeldUntil, &t.Active, &t.CreatedAt, &t.UpdatedAt, &t.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *TableRepo) Create(ctx context.Context, t *domain.Table) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO tables (id, venue_id, label, kind, zone, seats, public_code, state, held_until, active, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		t.ID, t.VenueID, t.Label, t.Kind, t.Zone, t.Seats, t.PublicCode, t.State, t.HeldUntil, t.Active, t.CreatedAt, t.UpdatedAt)
	if err != nil {
		if isUnique(err) {
			return domain.ErrConflict
		}
		return err
	}
	return nil
}

func (r *TableRepo) GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.Table, error) {
	t, err := scanTable(r.q(ctx).QueryRow(ctx,
		`SELECT `+tableCols+` FROM tables WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return t, nil
}

func (r *TableRepo) GetByPublicCode(ctx context.Context, venueID uuid.UUID, code string) (*domain.Table, error) {
	t, err := scanTable(r.q(ctx).QueryRow(ctx,
		`SELECT `+tableCols+` FROM tables WHERE venue_id=$1 AND public_code=$2 AND deleted_at IS NULL`, venueID, code))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return t, nil
}

func (r *TableRepo) ListByVenue(ctx context.Context, venueID uuid.UUID) ([]domain.Table, error) {
	rows, err := r.q(ctx).Query(ctx,
		`SELECT `+tableCols+` FROM tables WHERE venue_id=$1 AND deleted_at IS NULL
		 ORDER BY zone, label`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Table{}
	for rows.Next() {
		t, err := scanTable(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (r *TableRepo) Update(ctx context.Context, t *domain.Table) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE tables SET label=$3, kind=$4, zone=$5, seats=$6, active=$7, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		t.VenueID, t.ID, t.Label, t.Kind, t.Zone, t.Seats, t.Active)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *TableRepo) SetState(ctx context.Context, venueID, id uuid.UUID, state domain.TableState, heldUntil *time.Time) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE tables SET state=$3, held_until=$4, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		venueID, id, state, heldUntil)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *TableRepo) SoftDelete(ctx context.Context, venueID, id uuid.UUID) error {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE tables SET deleted_at=now(), updated_at=now()
		 WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *TableRepo) ReleaseExpiredHolds(ctx context.Context, now time.Time) (int, error) {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE tables SET state=$2, held_until=NULL, updated_at=now()
		WHERE state=$3 AND held_until IS NOT NULL AND held_until < $1 AND deleted_at IS NULL`,
		now, domain.TableAvailable, domain.TableBooked)
	if err != nil {
		return 0, err
	}
	return int(ct.RowsAffected()), nil
}
