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

// UserRepo is the Postgres implementation of repository.UserRepository.
type UserRepo struct{ *Store }

// NewUserRepo constructs a UserRepo.
func NewUserRepo(s *Store) *UserRepo { return &UserRepo{s} }

var _ repository.UserRepository = (*UserRepo)(nil)

const userCols = `id, venue_id, email, password_hash, first_name, last_name, status,
	must_change_password, password_changed_at, failed_login_count, locked_until, invited_by,
	mfa_enabled, mfa_secret_enc, email_verified, email_verified_at,
	temp_pw_reminder_count, temp_pw_reminder_at,
	created_at, updated_at, deleted_at`

func (r *UserRepo) Create(ctx context.Context, u *domain.User) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO users (id, venue_id, email, password_hash, first_name, last_name, status,
			must_change_password, password_changed_at, invited_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		u.ID, u.VenueID, u.Email, u.PasswordHash, u.FirstName, u.LastName, u.Status,
		u.MustChangePassword, u.PasswordChangedAt, u.InvitedBy, u.CreatedAt, u.UpdatedAt)
	if err != nil {
		if isUnique(err) {
			return domain.ErrConflict
		}
		return err
	}
	return nil
}

func (r *UserRepo) GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.User, error) {
	return r.scanOne(ctx, `WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id)
}

func (r *UserRepo) GetByIDUnscoped(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	return r.scanOne(ctx, `WHERE id=$1 AND deleted_at IS NULL`, id)
}

func (r *UserRepo) GetByEmail(ctx context.Context, venueID uuid.UUID, email string) (*domain.User, error) {
	return r.scanOne(ctx, `WHERE venue_id=$1 AND lower(email)=lower($2) AND deleted_at IS NULL`, venueID, email)
}

func (r *UserRepo) ListByVenue(ctx context.Context, venueID uuid.UUID) ([]domain.User, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT `+userCols+` FROM users
		WHERE venue_id=$1 AND deleted_at IS NULL ORDER BY created_at`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (r *UserRepo) Update(ctx context.Context, u *domain.User) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE users SET email=$3, first_name=$4, last_name=$5, status=$6, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		u.VenueID, u.ID, u.Email, u.FirstName, u.LastName, u.Status)
	if err != nil {
		if isUnique(err) {
			return domain.ErrConflict
		}
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *UserRepo) SetPassword(ctx context.Context, id uuid.UUID, hash string, mustChange bool) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE users SET password_hash=$2, must_change_password=$3, password_changed_at=now(),
			failed_login_count=0, locked_until=NULL, updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL`, id, hash, mustChange)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *UserRepo) RecordLoginFailure(ctx context.Context, id uuid.UUID) (int, error) {
	var count int
	err := r.q(ctx).QueryRow(ctx, `
		UPDATE users SET failed_login_count = failed_login_count + 1, updated_at=now()
		WHERE id=$1 RETURNING failed_login_count`, id).Scan(&count)
	return count, err
}

func (r *UserRepo) ResetLoginState(ctx context.Context, id uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE users SET failed_login_count=0, locked_until=NULL, updated_at=now() WHERE id=$1`, id)
	return err
}

func (r *UserRepo) Lock(ctx context.Context, id uuid.UUID, until time.Time) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE users SET locked_until=$2, updated_at=now() WHERE id=$1`, id, until)
	return err
}

func (r *UserRepo) SetMFASecret(ctx context.Context, id uuid.UUID, secretEnc string) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE users SET mfa_secret_enc=$2, updated_at=now() WHERE id=$1`, id, secretEnc)
	return err
}

func (r *UserRepo) SetMFAEnabled(ctx context.Context, id uuid.UUID, enabled bool) error {
	q := `UPDATE users SET mfa_enabled=$2, updated_at=now() WHERE id=$1`
	if !enabled {
		q = `UPDATE users SET mfa_enabled=false, mfa_secret_enc='', updated_at=now() WHERE id=$1`
		_, err := r.q(ctx).Exec(ctx, q, id)
		return err
	}
	_, err := r.q(ctx).Exec(ctx, q, id, enabled)
	return err
}

func (r *UserRepo) SetEmailVerified(ctx context.Context, id uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE users SET email_verified=true, email_verified_at=now(), updated_at=now() WHERE id=$1`, id)
	return err
}

func (r *UserRepo) ActivateInvited(ctx context.Context, id uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE users SET status=$2, updated_at=now() WHERE id=$1 AND status=$3 AND deleted_at IS NULL`,
		id, domain.UserActive, domain.UserInvited)
	return err
}

func (r *UserRepo) SoftDelete(ctx context.Context, venueID, id uuid.UUID) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE users SET deleted_at=now(), status=$3, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		venueID, id, domain.UserDisabled)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// staffProfileCols adds a person's roles, shift state and last sign-in to userCols.
const staffProfileCols = userCols + `,
	COALESCE((SELECT json_agg(json_build_object('id', ro.id, 'name', ro.name, 'is_system', ro.is_system) ORDER BY ro.name)
		FROM user_roles ur JOIN roles ro ON ro.id = ur.role_id WHERE ur.user_id = users.id), '[]'),
	EXISTS (SELECT 1 FROM waiter_availability w
		WHERE w.user_id = users.id AND w.venue_id = users.venue_id AND w.available),
	(SELECT max(s.created_at) FROM sessions s WHERE s.user_id = users.id)`

// withExtra scans columns selected after the ones scanUser knows about.
type withExtra struct {
	scanner
	extra []any
}

func (w withExtra) Scan(dest ...any) error { return w.scanner.Scan(append(dest, w.extra...)...) }

func scanStaff(s scanner) (*domain.StaffProfile, error) {
	var p domain.StaffProfile
	var roles []byte
	u, err := scanUser(withExtra{s, []any{&roles, &p.OnShift, &p.LastSignInAt}})
	if err != nil {
		return nil, err
	}
	p.User = *u
	return &p, json.Unmarshal(roles, &p.Roles)
}

func (r *UserRepo) staffOne(ctx context.Context, where string, args ...any) (*domain.StaffProfile, error) {
	p, err := scanStaff(r.q(ctx).QueryRow(ctx, `SELECT `+staffProfileCols+` FROM users `+where, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return p, err
}

func (r *UserRepo) ListStaff(ctx context.Context, venueID uuid.UUID, withRemoved bool) ([]domain.StaffProfile, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT `+staffProfileCols+` FROM users
		WHERE venue_id=$1 AND (deleted_at IS NULL OR $2) ORDER BY deleted_at IS NOT NULL, created_at`,
		venueID, withRemoved)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.StaffProfile{}
	for rows.Next() {
		p, err := scanStaff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *UserRepo) GetStaff(ctx context.Context, venueID, id uuid.UUID) (*domain.StaffProfile, error) {
	return r.staffOne(ctx, `WHERE venue_id=$1 AND id=$2`, venueID, id)
}

func (r *UserRepo) GetStaffByEmail(ctx context.Context, venueID uuid.UUID, email string) (*domain.StaffProfile, error) {
	return r.staffOne(ctx, `WHERE venue_id=$1 AND lower(email)=lower($2)`, venueID, email)
}

func (r *UserRepo) ReplaceRoles(ctx context.Context, userID uuid.UUID, roleIDs []uuid.UUID) error {
	if _, err := r.q(ctx).Exec(ctx,
		`DELETE FROM user_roles WHERE user_id=$1 AND NOT role_id = ANY($2)`, userID, roleIDs); err != nil {
		return err
	}
	_, err := r.q(ctx).Exec(ctx, `INSERT INTO user_roles (user_id, role_id)
		SELECT $1, unnest($2::uuid[]) ON CONFLICT DO NOTHING`, userID, roleIDs)
	return err
}

func (r *UserRepo) Restore(ctx context.Context, venueID, id uuid.UUID, status domain.UserStatus) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE users SET deleted_at=NULL, status=$3, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NOT NULL`, venueID, id, status)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *UserRepo) ExpireTokens(ctx context.Context, id uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `UPDATE sessions SET stale_refresh_hash = refresh_token_hash
		WHERE user_id=$1 AND revoked_at IS NULL AND expires_at > now()`, id)
	return err
}

func (r *UserRepo) StaffActivity(ctx context.Context, venueID, userID uuid.UUID, limit int) ([]domain.StaffActivity, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT action, path, status, created_at FROM audit_logs
		WHERE actor_user_id=$1 AND venue_id=$2 ORDER BY created_at DESC LIMIT $3`, userID, venueID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.StaffActivity{}
	for rows.Next() {
		var a domain.StaffActivity
		if err := rows.Scan(&a.Action, &a.Path, &a.Status, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *UserRepo) StaleTempPasswords(ctx context.Context, createdBefore, remindedBefore time.Time, maxReminders int) ([]domain.User, error) {
	// Due when: temp password still unchanged, account old enough, under the
	// reminder cap, and either never reminded or last reminded before the
	// interval cutoff. Spacing is best-effort — a run that finds it due sends it.
	rows, err := r.q(ctx).Query(ctx, `SELECT `+userCols+` FROM users
		WHERE must_change_password = true AND deleted_at IS NULL
		  AND status <> $1 AND created_at < $2
		  AND temp_pw_reminder_count < $3
		  AND (temp_pw_reminder_at IS NULL OR temp_pw_reminder_at < $4)
		ORDER BY created_at`,
		domain.UserDisabled, createdBefore, maxReminders, remindedBefore)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// RecordTempPasswordReminder bumps the reminder counter and stamps the send time
// so the next run spaces the following nudge and the cap is enforced.
func (r *UserRepo) RecordTempPasswordReminder(ctx context.Context, userID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `UPDATE users
		SET temp_pw_reminder_count = temp_pw_reminder_count + 1,
		    temp_pw_reminder_at = now(), updated_at = now()
		WHERE id = $1`, userID)
	return err
}

func (r *UserRepo) scanOne(ctx context.Context, where string, args ...any) (*domain.User, error) {
	u, err := scanUser(r.q(ctx).QueryRow(ctx, `SELECT `+userCols+` FROM users `+where, args...))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return u, nil
}

// scanner is satisfied by both pgx.Row and pgx.Rows.
type scanner interface{ Scan(dest ...any) error }

func scanUser(s scanner) (*domain.User, error) {
	var u domain.User
	err := s.Scan(&u.ID, &u.VenueID, &u.Email, &u.PasswordHash, &u.FirstName,
		&u.LastName, &u.Status, &u.MustChangePassword, &u.PasswordChangedAt,
		&u.FailedLoginCount, &u.LockedUntil, &u.InvitedBy,
		&u.MFAEnabled, &u.MFASecretEnc, &u.EmailVerified, &u.EmailVerifiedAt,
		&u.TempPWReminderCount, &u.TempPWReminderAt,
		&u.CreatedAt, &u.UpdatedAt, &u.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &u, nil
}
