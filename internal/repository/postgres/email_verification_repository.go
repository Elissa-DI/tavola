package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// EmailVerificationRepo is the Postgres implementation of
// repository.EmailVerificationRepository.
type EmailVerificationRepo struct{ *Store }

// NewEmailVerificationRepo constructs an EmailVerificationRepo.
func NewEmailVerificationRepo(s *Store) *EmailVerificationRepo { return &EmailVerificationRepo{s} }

var _ repository.EmailVerificationRepository = (*EmailVerificationRepo)(nil)

func (r *EmailVerificationRepo) Create(ctx context.Context, t *domain.EmailVerificationToken) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO email_verification_tokens (id, user_id, token_hash, expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5)`,
		t.ID, t.UserID, t.TokenHash, t.ExpiresAt, t.CreatedAt)
	return err
}

func (r *EmailVerificationRepo) GetByHash(ctx context.Context, tokenHash string) (*domain.EmailVerificationToken, error) {
	var t domain.EmailVerificationToken
	err := r.q(ctx).QueryRow(ctx, `
		SELECT id, user_id, token_hash, expires_at, used_at, created_at
		FROM email_verification_tokens WHERE token_hash=$1`, tokenHash).
		Scan(&t.ID, &t.UserID, &t.TokenHash, &t.ExpiresAt, &t.UsedAt, &t.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &t, nil
}

func (r *EmailVerificationRepo) MarkUsed(ctx context.Context, id uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE email_verification_tokens SET used_at=now() WHERE id=$1 AND used_at IS NULL`, id)
	return err
}

func (r *EmailVerificationRepo) DeleteForUser(ctx context.Context, userID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `DELETE FROM email_verification_tokens WHERE user_id=$1`, userID)
	return err
}
