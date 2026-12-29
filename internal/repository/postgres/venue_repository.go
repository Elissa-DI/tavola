package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// VenueRepo is the Postgres implementation of repository.VenueRepository.
type VenueRepo struct{ *Store }

// NewVenueRepo constructs a VenueRepo.
func NewVenueRepo(s *Store) *VenueRepo { return &VenueRepo{s} }

var _ repository.VenueManager = (*VenueRepo)(nil)

func (r *VenueRepo) Create(ctx context.Context, v *domain.Venue) error {
	modules, err := json.Marshal(v.Modules)
	if err != nil {
		return err
	}
	_, err = r.q(ctx).Exec(ctx, `
		INSERT INTO venues (id, name, slug, venue_type, deployment, status, modules, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		v.ID, v.Name, v.Slug, v.Type, v.Deployment, v.Status, modules, v.CreatedAt, v.UpdatedAt)
	if err != nil {
		if isUnique(err) {
			return domain.ErrConflict
		}
		return err
	}
	return nil
}

func (r *VenueRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.Venue, error) {
	return r.scanOne(ctx, `WHERE id = $1 AND deleted_at IS NULL`, id)
}

func (r *VenueRepo) GetBySlug(ctx context.Context, slug string) (*domain.Venue, error) {
	return r.scanOne(ctx, `WHERE slug = $1 AND deleted_at IS NULL`, slug)
}

func (r *VenueRepo) Update(ctx context.Context, v *domain.Venue) error {
	modules, err := json.Marshal(v.Modules)
	if err != nil {
		return err
	}
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE venues SET name=$2, venue_type=$3, status=$4, modules=$5, deployment=$6, updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL`,
		v.ID, v.Name, v.Type, v.Status, modules, v.Deployment)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// SetPayTiming writes only this rule, so it cannot undo another change.
func (r *VenueRepo) SetPayTiming(ctx context.Context, id uuid.UUID, t domain.PayTiming) error {
	return r.one(ctx, `UPDATE venues SET pay_timing=$2, updated_at=now() WHERE id=$1 AND deleted_at IS NULL`, id, t)
}

const venueSelect = `SELECT id, name, slug, venue_type, deployment, status, modules,
	pay_timing, created_at, updated_at, deleted_at, purge_after FROM venues `

func (r *VenueRepo) List(ctx context.Context) ([]domain.Venue, error) {
	return r.list(ctx, `WHERE deleted_at IS NULL ORDER BY created_at DESC`)
}

func (r *VenueRepo) ListDeleted(ctx context.Context) ([]domain.Venue, error) {
	return r.list(ctx, `WHERE deleted_at IS NOT NULL ORDER BY deleted_at DESC`)
}

func (r *VenueRepo) GetDeleted(ctx context.Context, id uuid.UUID) (*domain.Venue, error) {
	return r.scanOne(ctx, `WHERE id = $1 AND deleted_at IS NOT NULL`, id)
}

func (r *VenueRepo) SlugTaken(ctx context.Context, slug string) (bool, error) {
	var taken bool
	err := r.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM venues WHERE slug=$1)`, slug).Scan(&taken)
	return taken, err
}

func (r *VenueRepo) SoftDelete(ctx context.Context, id uuid.UUID, purgeAfter time.Time) error {
	return r.one(ctx, `UPDATE venues SET deleted_at=now(), purge_after=$2, updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL`, id, purgeAfter)
}

// Restore brings a venue back while its purge date is still ahead.
func (r *VenueRepo) Restore(ctx context.Context, id uuid.UUID) error {
	return r.one(ctx, `UPDATE venues SET deleted_at=NULL, purge_after=NULL, updated_at=now()
		WHERE id=$1 AND deleted_at IS NOT NULL AND purge_after > now()`, id)
}

func (r *VenueRepo) RevokeSessions(ctx context.Context, venueID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `UPDATE sessions SET revoked_at=now()
		WHERE venue_id=$1 AND revoked_at IS NULL`, venueID)
	return err
}

func (r *VenueRepo) list(ctx context.Context, where string) ([]domain.Venue, error) {
	rows, err := r.q(ctx).Query(ctx, venueSelect+where)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Venue{}
	for rows.Next() {
		v, err := scanVenue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

func (r *VenueRepo) scanOne(ctx context.Context, where string, args ...any) (*domain.Venue, error) {
	v, err := scanVenue(r.q(ctx).QueryRow(ctx, venueSelect+where, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return v, err
}

func scanVenue(s scanner) (*domain.Venue, error) {
	var v domain.Venue
	var modules []byte
	if err := s.Scan(&v.ID, &v.Name, &v.Slug, &v.Type, &v.Deployment, &v.Status, &modules,
		&v.PayTiming, &v.CreatedAt, &v.UpdatedAt, &v.DeletedAt, &v.PurgeAfter); err != nil {
		return nil, err
	}
	if len(modules) > 0 {
		_ = json.Unmarshal(modules, &v.Modules)
	}
	if v.Modules == nil {
		v.Modules = map[domain.Module]bool{}
	}
	return &v, nil
}
