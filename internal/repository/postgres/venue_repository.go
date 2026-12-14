package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// VenueRepo is the Postgres implementation of repository.VenueRepository.
type VenueRepo struct{ *Store }

// NewVenueRepo constructs a VenueRepo.
func NewVenueRepo(s *Store) *VenueRepo { return &VenueRepo{s} }

var _ repository.VenueRepository = (*VenueRepo)(nil)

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

func (r *VenueRepo) List(ctx context.Context) ([]domain.Venue, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id, name, slug, venue_type, deployment, status, modules, created_at, updated_at, deleted_at
		FROM venues WHERE deleted_at IS NULL ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Venue{}
	for rows.Next() {
		var v domain.Venue
		var modules []byte
		if err := rows.Scan(&v.ID, &v.Name, &v.Slug, &v.Type, &v.Deployment, &v.Status, &modules,
			&v.CreatedAt, &v.UpdatedAt, &v.DeletedAt); err != nil {
			return nil, err
		}
		if len(modules) > 0 {
			_ = json.Unmarshal(modules, &v.Modules)
		}
		if v.Modules == nil {
			v.Modules = map[domain.Module]bool{}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *VenueRepo) scanOne(ctx context.Context, where string, args ...any) (*domain.Venue, error) {
	var v domain.Venue
	var modules []byte
	err := r.q(ctx).QueryRow(ctx, `
		SELECT id, name, slug, venue_type, deployment, status, modules, created_at, updated_at, deleted_at
		FROM venues `+where, args...).
		Scan(&v.ID, &v.Name, &v.Slug, &v.Type, &v.Deployment, &v.Status, &modules,
			&v.CreatedAt, &v.UpdatedAt, &v.DeletedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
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
