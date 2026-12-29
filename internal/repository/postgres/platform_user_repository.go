package postgres

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// PlatformUserRepo reads and manages users across every venue.
type PlatformUserRepo struct{ *Store }

// NewPlatformUserRepo constructs a PlatformUserRepo.
func NewPlatformUserRepo(s *Store) *PlatformUserRepo { return &PlatformUserRepo{s} }

var _ repository.PlatformUserRepository = (*PlatformUserRepo)(nil)

// userLockedUntil is the later of the two locks while it is still in force.
const userLockedUntil = `(CASE WHEN GREATEST(u.locked_until, u.admin_locked_until) > now()
	THEN GREATEST(u.locked_until, u.admin_locked_until) END)`

const platformUserSelect = `
	SELECT u.id, u.venue_id, v.name, v.slug, v.deleted_at IS NOT NULL, u.email, u.first_name,
		u.last_name, u.status, r.names, u.mfa_enabled, u.email_verified, u.must_change_password,
		` + userLockedUntil + `, s.last_at, COALESCE(s.active, 0), u.created_at, u.deleted_at`

const platformUserFrom = `
	FROM users u
	JOIN venues v ON v.id = u.venue_id
	LEFT JOIN LATERAL (
		SELECT COALESCE(array_agg(ro.name ORDER BY ro.name), '{}') AS names
		FROM user_roles ur JOIN roles ro ON ro.id = ur.role_id WHERE ur.user_id = u.id
	) r ON true
	LEFT JOIN LATERAL (
		SELECT max(created_at) AS last_at,
			count(*) FILTER (WHERE revoked_at IS NULL AND expires_at > now()) AS active
		FROM sessions WHERE user_id = u.id
	) s ON true`

var platformUserSorts = map[string]string{
	"name":         "lower(u.first_name || ' ' || u.last_name)",
	"email":        "lower(u.email)",
	"venue":        "lower(v.name)",
	"created":      "u.created_at",
	"last_session": "s.last_at",
}

// userStatusConds maps the console's statuses. "Locked" overlaps the others.
var userStatusConds = map[string]string{
	"active":   "(u.deleted_at IS NULL AND u.status = 'active')",
	"invited":  "(u.deleted_at IS NULL AND u.status = 'invited')",
	"disabled": "(u.deleted_at IS NULL AND u.status = 'disabled')",
	"locked":   "(u.deleted_at IS NULL AND GREATEST(u.locked_until, u.admin_locked_until) > now())",
	"deleted":  "u.deleted_at IS NOT NULL",
}

func (r *PlatformUserRepo) List(ctx context.Context, f domain.PlatformUserFilter) ([]domain.PlatformUser, int, error) {
	var w where
	if f.Query != "" {
		p := like(f.Query)
		w.add(`(u.email ILIKE ? OR (u.first_name || ' ' || u.last_name) ILIKE ? OR v.name ILIKE ? OR v.slug ILIKE ?)`, p, p, p, p)
	}
	if len(f.VenueIDs) > 0 {
		w.add(`u.venue_id = ANY(?)`, f.VenueIDs)
	}
	var statuses []string
	for _, s := range f.Statuses {
		if cond, ok := userStatusConds[s]; ok {
			statuses = append(statuses, cond)
		}
	}
	if len(statuses) > 0 {
		w.add("(" + strings.Join(statuses, " OR ") + ")")
	} else {
		w.add("u.deleted_at IS NULL")
	}
	if len(f.Roles) > 0 {
		w.add(`r.names && ?::text[]`, f.Roles)
	}
	if f.MFA != nil {
		w.add(`u.mfa_enabled = ?`, *f.MFA)
	}
	if f.SessionFrom != nil {
		w.add(`s.last_at >= ?`, *f.SessionFrom)
	}
	if f.SessionTo != nil {
		w.add(`s.last_at <= ?`, *f.SessionTo)
	}
	if f.CreatedFrom != nil {
		w.add(`u.created_at >= ?`, *f.CreatedFrom)
	}
	if f.CreatedTo != nil {
		w.add(`u.created_at <= ?`, *f.CreatedTo)
	}

	var total int
	if err := r.q(ctx).QueryRow(ctx, `SELECT count(*)`+platformUserFrom+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order, ok := platformUserSorts[f.Sort]
	if !ok {
		order, f.Desc = platformUserSorts["created"], true
	}
	if f.Desc {
		order += " DESC"
	}
	cond := w.sql()
	rows, err := r.q(ctx).Query(ctx, platformUserSelect+platformUserFrom+cond+
		" ORDER BY "+order+" NULLS LAST, u.id LIMIT "+w.arg(f.Limit)+" OFFSET "+w.arg(f.Offset), w.args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []domain.PlatformUser{}
	for rows.Next() {
		u, err := scanPlatformUser(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *u)
	}
	return out, total, rows.Err()
}

func (r *PlatformUserRepo) Stats(ctx context.Context) (domain.PlatformUserStats, error) {
	var s domain.PlatformUserStats
	err := r.q(ctx).QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE u.deleted_at IS NULL),
		count(*) FILTER (WHERE `+userStatusConds["active"]+`),
		count(*) FILTER (WHERE `+userStatusConds["invited"]+`),
		count(*) FILTER (WHERE `+userStatusConds["disabled"]+`),
		count(*) FILTER (WHERE `+userStatusConds["locked"]+`),
		count(*) FILTER (WHERE u.deleted_at IS NULL AND u.mfa_enabled),
		count(*) FILTER (WHERE `+userStatusConds["deleted"]+`)
		FROM users u`).
		Scan(&s.Total, &s.Active, &s.Invited, &s.Suspended, &s.Locked, &s.MFA, &s.Deleted)
	return s, err
}

func (r *PlatformUserRepo) Get(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	u, err := scanPlatformUser(r.q(ctx).QueryRow(ctx,
		platformUserSelect+platformUserFrom+` WHERE u.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return u, err
}

func (r *PlatformUserRepo) RoleNames(ctx context.Context) ([]string, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT DISTINCT name FROM roles ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r *PlatformUserRepo) UpdateName(ctx context.Context, id uuid.UUID, first, last string) error {
	return r.one(ctx, `UPDATE users SET first_name=$2, last_name=$3, updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL`, id, first, last)
}

func (r *PlatformUserRepo) SetStatus(ctx context.Context, id uuid.UUID, status domain.UserStatus) error {
	return r.one(ctx, `UPDATE users SET status=$2, updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL`, id, status)
}

func (r *PlatformUserRepo) Lock(ctx context.Context, id uuid.UUID, until *time.Time) error {
	return r.one(ctx, `UPDATE users SET locked_until=$2, admin_locked_until=$2, failed_login_count=0, updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL`, id, until)
}

func (r *PlatformUserRepo) Delete(ctx context.Context, id uuid.UUID) error {
	return r.one(ctx, `UPDATE users SET deleted_at=now(), status=$2, updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL`, id, domain.UserDisabled)
}

func (r *PlatformUserRepo) Restore(ctx context.Context, id uuid.UUID, status domain.UserStatus) error {
	err := r.one(ctx, `UPDATE users SET deleted_at=NULL, status=$2, updated_at=now()
		WHERE id=$1 AND deleted_at IS NOT NULL`, id, status)
	if isUnique(err) {
		return domain.ErrConflict
	}
	return err
}

func (r *PlatformUserRepo) LockActiveOwners(ctx context.Context, venueID uuid.UUID) ([]uuid.UUID, error) {
	// The venue row is the lock, not the owners' rows: taking a role away does not
	// touch the user, so waiting on users would return owners already demoted. The
	// owners are read by a second statement, which sees what the last holder did.
	if err := r.one(ctx, `SELECT 1 FROM venues WHERE id=$1 FOR NO KEY UPDATE`, venueID); err != nil {
		return nil, err
	}
	rows, err := r.q(ctx).Query(ctx, `
		SELECT u.id FROM users u
		WHERE u.venue_id = $1 AND u.deleted_at IS NULL AND u.status = 'active'
			AND (u.admin_locked_until IS NULL OR u.admin_locked_until <= now())
			AND (NOT u.must_change_password OR u.password_changed_at IS NOT NULL)
			AND EXISTS (SELECT 1 FROM user_roles ur JOIN roles ro ON ro.id = ur.role_id
				WHERE ur.user_id = u.id AND ro.name = $2 AND ro.is_system)
		ORDER BY u.id`, venueID, domain.OwnerRole)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// one runs a statement that must touch a row, else ErrNotFound.
func (s *Store) one(ctx context.Context, sql string, args ...any) error {
	ct, err := s.q(ctx).Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func scanPlatformUser(s scanner) (*domain.PlatformUser, error) {
	var u domain.PlatformUser
	err := s.Scan(&u.ID, &u.VenueID, &u.VenueName, &u.VenueSlug, &u.VenueDeleted, &u.Email, &u.FirstName,
		&u.LastName, &u.Status, &u.Roles, &u.MFAEnabled, &u.EmailVerified, &u.MustChangePassword,
		&u.LockedUntil, &u.LastSessionAt, &u.ActiveSessions, &u.CreatedAt, &u.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &u, nil
}
