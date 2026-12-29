package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// foreignKeyViolation is raised when a referenced row is deleted or missing.
const foreignKeyViolation = "23503"

func isForeignKey(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation
}

// --- Venue types ---

// VenueTypeRepo persists the admin-managed venue types.
type VenueTypeRepo struct{ *Store }

// NewVenueTypeRepo constructs a VenueTypeRepo.
func NewVenueTypeRepo(s *Store) *VenueTypeRepo { return &VenueTypeRepo{s} }

var _ repository.VenueTypeRepository = (*VenueTypeRepo)(nil)

const venueTypeSelect = `SELECT t.key, t.name, t.icon, t.active, t.sort_order,
	(SELECT count(*) FROM venues v WHERE v.venue_type = t.key), t.created_at, t.updated_at
	FROM venue_types t`

func scanVenueType(s scanner) (*domain.VenueTypeDef, error) {
	var t domain.VenueTypeDef
	if err := s.Scan(&t.Key, &t.Name, &t.Icon, &t.Active, &t.SortOrder, &t.Venues,
		&t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *VenueTypeRepo) List(ctx context.Context) ([]domain.VenueTypeDef, error) {
	rows, err := r.q(ctx).Query(ctx, venueTypeSelect+` ORDER BY t.sort_order, t.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.VenueTypeDef{}
	for rows.Next() {
		t, err := scanVenueType(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (r *VenueTypeRepo) Get(ctx context.Context, key domain.VenueType) (*domain.VenueTypeDef, error) {
	t, err := scanVenueType(r.q(ctx).QueryRow(ctx, venueTypeSelect+` WHERE t.key=$1`, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return t, err
}

func (r *VenueTypeRepo) Create(ctx context.Context, t *domain.VenueTypeDef) error {
	_, err := r.q(ctx).Exec(ctx, `INSERT INTO venue_types (key, name, icon, active, sort_order)
		VALUES ($1,$2,$3,$4,$5)`, t.Key, t.Name, t.Icon, t.Active, t.SortOrder)
	if isUnique(err) {
		return domain.ErrConflict
	}
	return err
}

func (r *VenueTypeRepo) Update(ctx context.Context, t *domain.VenueTypeDef) error {
	return r.one(ctx, `UPDATE venue_types SET name=$2, icon=$3, active=$4, sort_order=$5, updated_at=now()
		WHERE key=$1`, t.Key, t.Name, t.Icon, t.Active, t.SortOrder)
}

func (r *VenueTypeRepo) Delete(ctx context.Context, key domain.VenueType) error {
	err := r.one(ctx, `DELETE FROM venue_types WHERE key=$1`, key)
	if isForeignKey(err) {
		return domain.ErrConflict
	}
	return err
}

// --- Role templates ---

// RoleTemplateRepo persists default roles and applies them to venues.
type RoleTemplateRepo struct{ *Store }

// NewRoleTemplateRepo constructs a RoleTemplateRepo.
func NewRoleTemplateRepo(s *Store) *RoleTemplateRepo { return &RoleTemplateRepo{s} }

var _ repository.RoleTemplateRepository = (*RoleTemplateRepo)(nil)

// systemRolePerms lists live venues' system roles with their sorted permissions.
const systemRolePerms = `
	SELECT ro.id, ro.name, COALESCE(array_agg(rp.permission_code ORDER BY rp.permission_code COLLATE "C")
		FILTER (WHERE rp.permission_code IS NOT NULL), '{}') AS codes
	FROM roles ro
	JOIN venues v ON v.id = ro.venue_id AND v.deleted_at IS NULL
	LEFT JOIN role_permissions rp ON rp.role_id = ro.id
	WHERE ro.is_system GROUP BY ro.id`

const roleTemplateSelect = `
	SELECT t.id, t.name, t.description, t.permissions, t.known_permissions, t.sort_order, t.updated_at,
		count(s.id), count(s.id) FILTER (WHERE s.codes <>
			ARRAY(SELECT p FROM unnest(t.permissions) p ORDER BY p COLLATE "C"))
	FROM role_templates t LEFT JOIN (` + systemRolePerms + `) s ON s.name = t.name`

func scanRoleTemplate(s scanner) (*domain.RoleTemplate, error) {
	var t domain.RoleTemplate
	if err := s.Scan(&t.ID, &t.Name, &t.Description, &t.Permissions, &t.KnownPermissions,
		&t.SortOrder, &t.UpdatedAt, &t.Venues, &t.Differs); err != nil {
		return nil, err
	}
	t.Locked = t.Name == domain.OwnerRole
	return &t, nil
}

func (r *RoleTemplateRepo) List(ctx context.Context) ([]domain.RoleTemplate, error) {
	rows, err := r.q(ctx).Query(ctx, roleTemplateSelect+` GROUP BY t.id ORDER BY t.sort_order, t.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.RoleTemplate{}
	for rows.Next() {
		t, err := scanRoleTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (r *RoleTemplateRepo) Get(ctx context.Context, id uuid.UUID) (*domain.RoleTemplate, error) {
	t, err := scanRoleTemplate(r.q(ctx).QueryRow(ctx, roleTemplateSelect+` WHERE t.id=$1 GROUP BY t.id`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return t, err
}

func (r *RoleTemplateRepo) Create(ctx context.Context, t *domain.RoleTemplate) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO role_templates (id, name, description, permissions, known_permissions, sort_order)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (name) DO NOTHING`,
		t.ID, t.Name, t.Description, codeList(t.Permissions), codeList(t.KnownPermissions), t.SortOrder)
	return err
}

func (r *RoleTemplateRepo) Update(ctx context.Context, t *domain.RoleTemplate) error {
	return r.one(ctx, `UPDATE role_templates SET description=$2, permissions=$3, known_permissions=$4, updated_at=now()
		WHERE id=$1`, t.ID, t.Description, codeList(t.Permissions), codeList(t.KnownPermissions))
}

func (r *RoleTemplateRepo) ApplyToVenues(ctx context.Context, name string, codes []string) ([]uuid.UUID, error) {
	var changed []uuid.UUID
	err := r.WithTx(ctx, func(ctx context.Context) error {
		rows, err := r.q(ctx).Query(ctx, `SELECT id FROM (`+systemRolePerms+`) s
			WHERE s.name = $1 AND s.codes <> ARRAY(SELECT p FROM unnest($2::text[]) p ORDER BY p COLLATE "C")`,
			name, codeList(codes))
		if err != nil {
			return err
		}
		if changed, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
			return err
		}
		if _, err = r.q(ctx).Exec(ctx, `DELETE FROM role_permissions
			WHERE role_id = ANY($1) AND permission_code <> ALL($2::text[])`, changed, codeList(codes)); err != nil {
			return err
		}
		_, err = r.q(ctx).Exec(ctx, `INSERT INTO role_permissions (role_id, permission_code)
			SELECT ro, p FROM unnest($1::uuid[]) ro CROSS JOIN unnest($2::text[]) p
			ON CONFLICT DO NOTHING`, changed, codeList(codes))
		return err
	})
	return changed, err
}

func (r *RoleTemplateRepo) VenueRoles(ctx context.Context, venueID uuid.UUID) ([]domain.VenueRole, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT ro.id, ro.venue_id, ro.name, ro.description, ro.is_system, ro.created_at, ro.updated_at,
			ARRAY(SELECT permission_code FROM role_permissions WHERE role_id = ro.id ORDER BY permission_code),
			(SELECT count(*) FROM user_roles ur JOIN users u ON u.id = ur.user_id
				WHERE ur.role_id = ro.id AND u.deleted_at IS NULL)
		FROM roles ro WHERE ro.venue_id = $1 ORDER BY ro.is_system DESC, ro.created_at, ro.name`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.VenueRole{}
	for rows.Next() {
		var v domain.VenueRole
		if err := rows.Scan(&v.ID, &v.VenueID, &v.Name, &v.Description, &v.IsSystem, &v.CreatedAt,
			&v.UpdatedAt, &v.Permissions, &v.Members); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *RoleTemplateRepo) UpdateRoleDescription(ctx context.Context, venueID, roleID uuid.UUID, description string) error {
	return r.one(ctx, `UPDATE roles SET description=$3, updated_at=now() WHERE venue_id=$1 AND id=$2`,
		venueID, roleID, description)
}

func (r *RoleTemplateRepo) ExpireTokens(ctx context.Context, roleIDs []uuid.UUID) (int, error) {
	if len(roleIDs) == 0 {
		return 0, nil
	}
	ct, err := r.q(ctx).Exec(ctx, `UPDATE sessions SET stale_refresh_hash = refresh_token_hash
		WHERE revoked_at IS NULL AND expires_at > now()
			AND user_id IN (SELECT user_id FROM user_roles WHERE role_id = ANY($1))`, roleIDs)
	return int(ct.RowsAffected()), err
}

// codeList keeps a nil slice from being stored as NULL.
func codeList(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// --- Settings ---

// SettingsRepo persists platform setting overrides.
type SettingsRepo struct{ *Store }

// NewSettingsRepo constructs a SettingsRepo.
func NewSettingsRepo(s *Store) *SettingsRepo { return &SettingsRepo{s} }

var _ repository.SettingsRepository = (*SettingsRepo)(nil)

func (r *SettingsRepo) All(ctx context.Context) (map[string]string, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT key, value FROM platform_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func (r *SettingsRepo) Save(ctx context.Context, values map[string]*string, by uuid.UUID) error {
	return r.WithTx(ctx, func(ctx context.Context) error {
		for k, v := range values {
			var err error
			if v == nil {
				_, err = r.q(ctx).Exec(ctx, `DELETE FROM platform_settings WHERE key=$1`, k)
			} else {
				_, err = r.q(ctx).Exec(ctx, `INSERT INTO platform_settings (key, value, updated_by)
					VALUES ($1,$2,$3) ON CONFLICT (key) DO UPDATE
					SET value=EXCLUDED.value, updated_by=EXCLUDED.updated_by, updated_at=now()`, k, *v, by)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}
