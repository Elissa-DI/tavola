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

var _ repository.PlatformSessionRepository = (*PlatformSessionRepo)(nil)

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

func (r *PlatformSessionRepo) IsActive(ctx context.Context, id uuid.UUID) (bool, error) {
	var active bool
	err := r.q(ctx).QueryRow(ctx,
		`SELECT revoked_at IS NULL AND expires_at > now() FROM platform_sessions WHERE id=$1`, id).Scan(&active)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return active, nil
}
