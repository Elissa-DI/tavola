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

// PackageRepo is the Postgres implementation of repository.PackageRepository.
type PackageRepo struct{ *Store }

// NewPackageRepo constructs a PackageRepo.
func NewPackageRepo(s *Store) *PackageRepo { return &PackageRepo{s} }

var _ repository.PackageRepository = (*PackageRepo)(nil)

func (r *PackageRepo) Create(ctx context.Context, p *domain.Package) error {
	quotas, err := json.Marshal(nonNilQuotas(p.Quotas))
	if err != nil {
		return err
	}
	_, err = r.q(ctx).Exec(ctx, `
		INSERT INTO packages (id, key, name, description, tier_rank, monthly_cents, annual_cents, is_default, active, quotas, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		p.ID, p.Key, p.Name, p.Description, p.TierRank, p.MonthlyCents, p.AnnualCents,
		p.IsDefault, p.Active, quotas, p.CreatedAt, p.UpdatedAt)
	if err != nil {
		if isUnique(err) {
			return domain.ErrConflict
		}
		return err
	}
	return nil
}

func (r *PackageRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.Package, error) {
	return r.scanOne(ctx, `WHERE id = $1 AND deleted_at IS NULL`, id)
}

func (r *PackageRepo) GetByKey(ctx context.Context, key string) (*domain.Package, error) {
	return r.scanOne(ctx, `WHERE lower(key) = lower($1) AND deleted_at IS NULL`, key)
}

func (r *PackageRepo) List(ctx context.Context) ([]domain.Package, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id, key, name, description, tier_rank, monthly_cents, annual_cents, is_default, active, quotas, created_at, updated_at, deleted_at
		FROM packages WHERE deleted_at IS NULL ORDER BY tier_rank, created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Package{}
	for rows.Next() {
		p, err := scanPackage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		feats, err := r.ListFeatures(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Features = feats
	}
	return out, nil
}

func (r *PackageRepo) Update(ctx context.Context, p *domain.Package) error {
	quotas, err := json.Marshal(nonNilQuotas(p.Quotas))
	if err != nil {
		return err
	}
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE packages SET name=$2, description=$3, tier_rank=$4, monthly_cents=$5, annual_cents=$6,
			is_default=$7, active=$8, quotas=$9, updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL`,
		p.ID, p.Name, p.Description, p.TierRank, p.MonthlyCents, p.AnnualCents, p.IsDefault, p.Active, quotas)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *PackageRepo) SoftDelete(ctx context.Context, id uuid.UUID) error {
	ct, err := r.q(ctx).Exec(ctx, `UPDATE packages SET deleted_at=now(), updated_at=now() WHERE id=$1 AND deleted_at IS NULL`, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *PackageRepo) AddFeature(ctx context.Context, packageID uuid.UUID, feature domain.Feature) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO package_features (package_id, feature) VALUES ($1, $2)
		ON CONFLICT (package_id, feature) DO NOTHING`,
		packageID, string(feature))
	return err
}

func (r *PackageRepo) RemoveFeature(ctx context.Context, packageID uuid.UUID, feature domain.Feature) error {
	_, err := r.q(ctx).Exec(ctx, `DELETE FROM package_features WHERE package_id=$1 AND feature=$2`,
		packageID, string(feature))
	return err
}

func (r *PackageRepo) ListFeatures(ctx context.Context, packageID uuid.UUID) ([]domain.Feature, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT feature FROM package_features WHERE package_id=$1 ORDER BY feature`, packageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Feature{}
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		out = append(out, domain.Feature(f))
	}
	return out, rows.Err()
}

func (r *PackageRepo) scanOne(ctx context.Context, where string, args ...any) (*domain.Package, error) {
	row := r.q(ctx).QueryRow(ctx, `
		SELECT id, key, name, description, tier_rank, monthly_cents, annual_cents, is_default, active, quotas, created_at, updated_at, deleted_at
		FROM packages `+where, args...)
	p, err := scanPackage(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	feats, err := r.ListFeatures(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	p.Features = feats
	return p, nil
}

func scanPackage(row scanner) (*domain.Package, error) {
	var p domain.Package
	var quotas []byte
	if err := row.Scan(&p.ID, &p.Key, &p.Name, &p.Description, &p.TierRank, &p.MonthlyCents,
		&p.AnnualCents, &p.IsDefault, &p.Active, &quotas, &p.CreatedAt, &p.UpdatedAt, &p.DeletedAt); err != nil {
		return nil, err
	}
	p.Quotas = map[string]int{}
	if len(quotas) > 0 {
		_ = json.Unmarshal(quotas, &p.Quotas)
	}
	p.Features = []domain.Feature{}
	return &p, nil
}

func nonNilQuotas(q map[string]int) map[string]int {
	if q == nil {
		return map[string]int{}
	}
	return q
}
