package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// GatedSessionRepo is the session store the app runs on. Every way of signing in
// ends in Create and every request checks IsActive, so the rules that can end
// access early live in these two places: the venue must be open, and the user
// must not be suspended, deleted or locked by a platform admin.
type GatedSessionRepo struct{ *SessionRepo }

// NewGatedSessionRepo constructs a GatedSessionRepo.
func NewGatedSessionRepo(s *Store) *GatedSessionRepo {
	return &GatedSessionRepo{NewSessionRepo(s)}
}

var _ repository.SessionRepository = (*GatedSessionRepo)(nil)

// Create refuses a new session for a closed venue or a blocked user.
func (r *GatedSessionRepo) Create(ctx context.Context, s *domain.Session) error {
	var venueOpen, userAllowed, locked bool
	err := r.q(ctx).QueryRow(ctx, `
		SELECT v.deleted_at IS NULL AND v.status = 'active',
			u.deleted_at IS NULL AND u.status NOT IN ('disabled', 'deleted'),
			COALESCE(u.admin_locked_until > now(), false)
		FROM users u JOIN venues v ON v.id = u.venue_id
		WHERE u.id = $1 AND u.venue_id = $2`, s.UserID, s.VenueID).Scan(&venueOpen, &userAllowed, &locked)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return domain.ErrUnauthorized
	case err != nil:
		return err
	case !venueOpen || !userAllowed:
		return domain.ErrForbidden
	case locked:
		return domain.ErrAccountLocked
	}
	return r.SessionRepo.Create(ctx, s)
}

// IsActive reports whether an access token of this session may still be used. A
// session marked stale (its user's permissions changed) is inactive until the
// next refresh rotates its hash and issues a token with the new permissions.
func (r *GatedSessionRepo) IsActive(ctx context.Context, id uuid.UUID) (bool, error) {
	var active bool
	err := r.q(ctx).QueryRow(ctx, `
		SELECT s.revoked_at IS NULL AND s.expires_at > now()
			AND s.stale_refresh_hash IS DISTINCT FROM s.refresh_token_hash
			AND u.deleted_at IS NULL AND u.status NOT IN ('disabled', 'deleted')
			AND (u.admin_locked_until IS NULL OR u.admin_locked_until <= now())
			AND v.deleted_at IS NULL AND v.status = 'active'
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		JOIN venues v ON v.id = s.venue_id
		WHERE s.id = $1`, id).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return active, err
}
