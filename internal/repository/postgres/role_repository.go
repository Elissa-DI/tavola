package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// RoleRepo is the Postgres implementation of repository.RoleRepository.
type RoleRepo struct{ *Store }

// NewRoleRepo constructs a RoleRepo.
func NewRoleRepo(s *Store) *RoleRepo { return &RoleRepo{s} }

var _ repository.RoleRepository = (*RoleRepo)(nil)

func (r *RoleRepo) Create(ctx context.Context, role *domain.Role) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO roles (id, venue_id, name, description, is_system, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		role.ID, role.VenueID, role.Name, role.Description, role.IsSystem, role.CreatedAt, role.UpdatedAt)
	if err != nil {
		if isUnique(err) {
			return domain.ErrConflict
		}
		return err
	}
	return nil
}

func (r *RoleRepo) GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.Role, error) {
	var role domain.Role
	err := r.q(ctx).QueryRow(ctx, `
		SELECT id, venue_id, name, description, is_system, created_at, updated_at
		FROM roles WHERE venue_id=$1 AND id=$2`, venueID, id).
		Scan(&role.ID, &role.VenueID, &role.Name, &role.Description, &role.IsSystem, &role.CreatedAt, &role.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	role.Permissions, err = r.permsForRole(ctx, role.ID)
	if err != nil {
		return nil, err
	}
	return &role, nil
}

func (r *RoleRepo) ListByVenue(ctx context.Context, venueID uuid.UUID) ([]domain.Role, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id, venue_id, name, description, is_system, created_at, updated_at
		FROM roles WHERE venue_id=$1 ORDER BY name`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Role
	for rows.Next() {
		var role domain.Role
		if err := rows.Scan(&role.ID, &role.VenueID, &role.Name, &role.Description,
			&role.IsSystem, &role.CreatedAt, &role.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, role)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Permissions, err = r.permsForRole(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *RoleRepo) SetPermissions(ctx context.Context, roleID uuid.UUID, codes []string) error {
	return r.WithTx(ctx, func(ctx context.Context) error {
		if _, err := r.q(ctx).Exec(ctx, `DELETE FROM role_permissions WHERE role_id=$1`, roleID); err != nil {
			return err
		}
		for _, code := range codes {
			if _, err := r.q(ctx).Exec(ctx,
				`INSERT INTO role_permissions (role_id, permission_code) VALUES ($1,$2)
				 ON CONFLICT DO NOTHING`, roleID, code); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *RoleRepo) AssignToUser(ctx context.Context, userID, roleID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx,
		`INSERT INTO user_roles (user_id, role_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
		userID, roleID)
	return err
}

func (r *RoleRepo) RolesForUser(ctx context.Context, userID uuid.UUID) ([]domain.Role, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT r.id, r.venue_id, r.name, r.description, r.is_system, r.created_at, r.updated_at
		FROM roles r JOIN user_roles ur ON ur.role_id = r.id
		WHERE ur.user_id=$1 ORDER BY r.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Role
	for rows.Next() {
		var role domain.Role
		if err := rows.Scan(&role.ID, &role.VenueID, &role.Name, &role.Description,
			&role.IsSystem, &role.CreatedAt, &role.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, role)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Permissions, err = r.permsForRole(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *RoleRepo) permsForRole(ctx context.Context, roleID uuid.UUID) ([]string, error) {
	rows, err := r.q(ctx).Query(ctx,
		`SELECT permission_code FROM role_permissions WHERE role_id=$1 ORDER BY permission_code`, roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var codes []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		codes = append(codes, c)
	}
	return codes, rows.Err()
}
