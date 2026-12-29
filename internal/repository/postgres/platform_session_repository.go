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

// PlatformSessionRepo is the Postgres implementation of
// repository.PlatformSessionRepository.
type PlatformSessionRepo struct{ *Store }

// NewPlatformSessionRepo constructs a PlatformSessionRepo.
func NewPlatformSessionRepo(s *Store) *PlatformSessionRepo { return &PlatformSessionRepo{s} }

var _ repository.PlatformSessionManager = (*PlatformSessionRepo)(nil)

func (r *PlatformSessionRepo) Create(ctx context.Context, s *domain.PlatformSession) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO platform_sessions (id, admin_id, refresh_token_hash, user_agent, ip, expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		s.ID, s.AdminID, s.RefreshTokenHash, s.UserAgent, s.IP, s.ExpiresAt, s.CreatedAt)
	return err
}

func (r *PlatformSessionRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.PlatformSession, error) {
	var s domain.PlatformSession
	err := r.q(ctx).QueryRow(ctx, `
		SELECT id, admin_id, refresh_token_hash, user_agent, ip, expires_at, revoked_at, created_at
		FROM platform_sessions WHERE id=$1`, id).
		Scan(&s.ID, &s.AdminID, &s.RefreshTokenHash, &s.UserAgent, &s.IP,
			&s.ExpiresAt, &s.RevokedAt, &s.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &s, nil
}

func (r *PlatformSessionRepo) Rotate(ctx context.Context, id uuid.UUID, newHash string, expiresAt time.Time) error {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE platform_sessions SET refresh_token_hash=$2, expires_at=$3 WHERE id=$1 AND revoked_at IS NULL`,
		id, newHash, expiresAt)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *PlatformSessionRepo) Revoke(ctx context.Context, id uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE platform_sessions SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL`, id)
	return err
}

func (r *PlatformSessionRepo) RevokeAllForAdmin(ctx context.Context, adminID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE platform_sessions SET revoked_at=now() WHERE admin_id=$1 AND revoked_at IS NULL`, adminID)
	return err
}

// IsActive also refuses a suspended or deleted admin, so their access tokens
// stop working at once.
func (r *PlatformSessionRepo) IsActive(ctx context.Context, id uuid.UUID) (bool, error) {
	var active bool
	err := r.q(ctx).QueryRow(ctx, `
		SELECT s.revoked_at IS NULL AND s.expires_at > now() AND a.deleted_at IS NULL AND a.status = 'active'
		FROM platform_sessions s JOIN platform_admins a ON a.id = s.admin_id WHERE s.id=$1`, id).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return active, err
}

func (r *PlatformSessionRepo) ListByAdmin(ctx context.Context, adminID uuid.UUID) ([]domain.PlatformSession, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id, admin_id, user_agent, ip, expires_at, revoked_at, created_at
		FROM platform_sessions WHERE admin_id=$1 ORDER BY created_at DESC LIMIT 50`, adminID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.PlatformSession{}
	for rows.Next() {
		var s domain.PlatformSession
		if err := rows.Scan(&s.ID, &s.AdminID, &s.UserAgent, &s.IP, &s.ExpiresAt, &s.RevokedAt, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *PlatformSessionRepo) RevokeAllForAdminExcept(ctx context.Context, adminID, keepID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `UPDATE platform_sessions SET revoked_at=now()
		WHERE admin_id=$1 AND id<>$2 AND revoked_at IS NULL`, adminID, keepID)
	return err
}
