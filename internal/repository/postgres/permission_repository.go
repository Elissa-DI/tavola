package postgres

import (
	"context"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// PermissionRepo is the Postgres implementation of repository.PermissionRepository.
type PermissionRepo struct{ *Store }

// NewPermissionRepo constructs a PermissionRepo.
func NewPermissionRepo(s *Store) *PermissionRepo { return &PermissionRepo{s} }

var _ repository.PermissionRepository = (*PermissionRepo)(nil)

func (r *PermissionRepo) Upsert(ctx context.Context, p domain.Permission) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO permissions (code, description) VALUES ($1,$2)
		ON CONFLICT (code) DO UPDATE SET description = EXCLUDED.description`,
		p.Code, p.Description)
	return err
}

func (r *PermissionRepo) List(ctx context.Context) ([]domain.Permission, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT code, description FROM permissions ORDER BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Permission
	for rows.Next() {
		var p domain.Permission
		if err := rows.Scan(&p.Code, &p.Description); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
