package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// AccountRepo is the Postgres implementation of repository.AccountRepository.
type AccountRepo struct{ *Store }

// NewAccountRepo constructs an AccountRepo.
func NewAccountRepo(s *Store) *AccountRepo { return &AccountRepo{s} }

var _ repository.AccountRepository = (*AccountRepo)(nil)

func (r *AccountRepo) UpdateName(ctx context.Context, venueID, userID uuid.UUID, first, last string) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE users SET first_name=$3, last_name=$4, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, userID, first, last)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *AccountRepo) EmailTaken(ctx context.Context, venueID uuid.UUID, email string) (bool, error) {
	var taken bool
	err := r.q(ctx).QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM users WHERE venue_id=$1 AND lower(email)=lower($2))`,
		venueID, email).Scan(&taken)
	return taken, err
}

func (r *AccountRepo) ReplaceEmailChange(ctx context.Context, c *domain.EmailChangeRequest) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO email_change_requests (id, user_id, new_email, token_hash, expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (user_id) DO UPDATE SET id=EXCLUDED.id, new_email=EXCLUDED.new_email,
			token_hash=EXCLUDED.token_hash, expires_at=EXCLUDED.expires_at, created_at=EXCLUDED.created_at`,
		c.ID, c.UserID, c.NewEmail, c.TokenHash, c.ExpiresAt, c.CreatedAt)
	return err
}

const emailChangeCols = `id, user_id, new_email, token_hash, expires_at, created_at`

func (r *AccountRepo) PendingEmailChange(ctx context.Context, userID uuid.UUID) (*domain.EmailChangeRequest, error) {
	return scanEmailChange(r.q(ctx).QueryRow(ctx,
		`SELECT `+emailChangeCols+` FROM email_change_requests WHERE user_id=$1 AND expires_at > now()`, userID))
}

func (r *AccountRepo) DeleteEmailChange(ctx context.Context, userID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `DELETE FROM email_change_requests WHERE user_id=$1`, userID)
	return err
}

func (r *AccountRepo) ConsumeEmailChange(ctx context.Context, tokenHash string) (*domain.EmailChangeRequest, error) {
	return scanEmailChange(r.q(ctx).QueryRow(ctx, `
		DELETE FROM email_change_requests WHERE token_hash=$1 AND expires_at > now()
		RETURNING `+emailChangeCols, tokenHash))
}

func scanEmailChange(row scanner) (*domain.EmailChangeRequest, error) {
	var c domain.EmailChangeRequest
	err := row.Scan(&c.ID, &c.UserID, &c.NewEmail, &c.TokenHash, &c.ExpiresAt, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *AccountRepo) SetVerifiedEmail(ctx context.Context, userID uuid.UUID, email string) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE users SET email=$2, email_verified=true, email_verified_at=now(), updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL`, userID, email)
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

// An owner who never set a password cannot sign in with one yet, so they do not
// count as someone able to take over.
func (r *AccountRepo) OtherActiveOwners(ctx context.Context, venueID, userID uuid.UUID) (int, error) {
	var n int
	err := r.q(ctx).QueryRow(ctx, `
		SELECT count(DISTINCT u.id) FROM users u
		JOIN user_roles ur ON ur.user_id = u.id
		JOIN roles ro ON ro.id = ur.role_id AND ro.is_system AND ro.name = 'Owner'
		WHERE u.venue_id=$1 AND u.id <> $2 AND u.deleted_at IS NULL AND u.status = $3
		  AND (u.admin_locked_until IS NULL OR u.admin_locked_until <= now())
		  AND (NOT u.must_change_password OR u.password_changed_at IS NOT NULL)`,
		venueID, userID, domain.UserActive).Scan(&n)
	return n, err
}
