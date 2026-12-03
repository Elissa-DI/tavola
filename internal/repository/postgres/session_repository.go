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

// SessionRepo is the Postgres implementation of repository.SessionRepository.
type SessionRepo struct{ *Store }

// NewSessionRepo constructs a SessionRepo.
func NewSessionRepo(s *Store) *SessionRepo { return &SessionRepo{s} }

var _ repository.SessionRepository = (*SessionRepo)(nil)

func (r *SessionRepo) Create(ctx context.Context, s *domain.Session) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO sessions (id, user_id, venue_id, refresh_token_hash, user_agent, ip, expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		s.ID, s.UserID, s.VenueID, s.RefreshTokenHash, s.UserAgent, s.IP, s.ExpiresAt, s.CreatedAt)
	return err
}

func (r *SessionRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.Session, error) {
	return r.scanOne(ctx, `WHERE id=$1`, id)
}

func (r *SessionRepo) GetByRefreshHash(ctx context.Context, hash string) (*domain.Session, error) {
	return r.scanOne(ctx, `WHERE refresh_token_hash=$1`, hash)
}

func (r *SessionRepo) Rotate(ctx context.Context, id uuid.UUID, newHash string, expiresAt time.Time) error {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE sessions SET refresh_token_hash=$2, expires_at=$3 WHERE id=$1 AND revoked_at IS NULL`,
		id, newHash, expiresAt)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *SessionRepo) Revoke(ctx context.Context, id uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `UPDATE sessions SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL`, id)
	return err
}

func (r *SessionRepo) RevokeAllForUser(ctx context.Context, userID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, userID)
	return err
}

func (r *SessionRepo) RevokeAllForUserExcept(ctx context.Context, userID, keepID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND id<>$2 AND revoked_at IS NULL`,
		userID, keepID)
	return err
}

func (r *SessionRepo) ListByUser(ctx context.Context, userID uuid.UUID) ([]domain.Session, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id, user_id, venue_id, refresh_token_hash, user_agent, ip, expires_at, revoked_at, created_at
		FROM sessions WHERE user_id=$1 ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Session{}
	for rows.Next() {
		var s domain.Session
		if err := rows.Scan(&s.ID, &s.UserID, &s.VenueID, &s.RefreshTokenHash, &s.UserAgent,
			&s.IP, &s.ExpiresAt, &s.RevokedAt, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *SessionRepo) IsActive(ctx context.Context, id uuid.UUID) (bool, error) {
	var active bool
	err := r.q(ctx).QueryRow(ctx,
		`SELECT revoked_at IS NULL AND expires_at > now() FROM sessions WHERE id=$1`, id).Scan(&active)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return active, nil
}

func (r *SessionRepo) scanOne(ctx context.Context, where string, args ...any) (*domain.Session, error) {
	var s domain.Session
	err := r.q(ctx).QueryRow(ctx, `
		SELECT id, user_id, venue_id, refresh_token_hash, user_agent, ip, expires_at, revoked_at, created_at
		FROM sessions `+where, args...).
		Scan(&s.ID, &s.UserID, &s.VenueID, &s.RefreshTokenHash, &s.UserAgent, &s.IP,
			&s.ExpiresAt, &s.RevokedAt, &s.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &s, nil
}
