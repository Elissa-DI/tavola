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

// PlatformAdminRepo is the Postgres implementation of
// repository.PlatformAdminRepository.
type PlatformAdminRepo struct{ *Store }

// NewPlatformAdminRepo constructs a PlatformAdminRepo.
func NewPlatformAdminRepo(s *Store) *PlatformAdminRepo { return &PlatformAdminRepo{s} }

var _ repository.PlatformAdminRepository = (*PlatformAdminRepo)(nil)

const platformAdminCols = `id, email, password_hash, name, status,
	must_change_password, password_changed_at, failed_login_count, locked_until,
	created_at, updated_at, deleted_at`

func (r *PlatformAdminRepo) Create(ctx context.Context, a *domain.PlatformAdmin) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO platform_admins (id, email, password_hash, name, status,
			must_change_password, password_changed_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		a.ID, a.Email, a.PasswordHash, a.Name, a.Status,
		a.MustChangePassword, a.PasswordChangedAt, a.CreatedAt, a.UpdatedAt)
	if err != nil {
		if isUnique(err) {
			return domain.ErrConflict
		}
		return err
	}
	return nil
}

func (r *PlatformAdminRepo) GetByEmail(ctx context.Context, email string) (*domain.PlatformAdmin, error) {
	return r.scanOne(ctx, `WHERE lower(email)=lower($1) AND deleted_at IS NULL`, email)
}

func (r *PlatformAdminRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.PlatformAdmin, error) {
	return r.scanOne(ctx, `WHERE id=$1 AND deleted_at IS NULL`, id)
}

func (r *PlatformAdminRepo) CountActive(ctx context.Context) (int, error) {
	var n int
	err := r.q(ctx).QueryRow(ctx,
		`SELECT count(*) FROM platform_admins WHERE deleted_at IS NULL`).Scan(&n)
	return n, err
}

func (r *PlatformAdminRepo) SetPassword(ctx context.Context, id uuid.UUID, hash string, mustChange bool) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE platform_admins SET password_hash=$2, must_change_password=$3, password_changed_at=now(),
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

func (r *PlatformAdminRepo) RecordLoginFailure(ctx context.Context, id uuid.UUID) (int, error) {
	var count int
	err := r.q(ctx).QueryRow(ctx, `
		UPDATE platform_admins SET failed_login_count = failed_login_count + 1, updated_at=now()
		WHERE id=$1 RETURNING failed_login_count`, id).Scan(&count)
	return count, err
}

func (r *PlatformAdminRepo) ResetLoginState(ctx context.Context, id uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE platform_admins SET failed_login_count=0, locked_until=NULL, updated_at=now() WHERE id=$1`, id)
	return err
}

func (r *PlatformAdminRepo) Lock(ctx context.Context, id uuid.UUID, until time.Time) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE platform_admins SET locked_until=$2, updated_at=now() WHERE id=$1`, id, until)
	return err
}

func (r *PlatformAdminRepo) scanOne(ctx context.Context, where string, args ...any) (*domain.PlatformAdmin, error) {
	var a domain.PlatformAdmin
	err := r.q(ctx).QueryRow(ctx, `SELECT `+platformAdminCols+` FROM platform_admins `+where, args...).
		Scan(&a.ID, &a.Email, &a.PasswordHash, &a.Name, &a.Status,
			&a.MustChangePassword, &a.PasswordChangedAt, &a.FailedLoginCount, &a.LockedUntil,
			&a.CreatedAt, &a.UpdatedAt, &a.DeletedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &a, nil
}
