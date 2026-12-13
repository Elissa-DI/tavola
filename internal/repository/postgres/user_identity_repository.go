package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// UserIdentityRepo is the Postgres implementation of
// repository.UserIdentityRepository.
type UserIdentityRepo struct{ *Store }

// NewUserIdentityRepo constructs a UserIdentityRepo.
func NewUserIdentityRepo(s *Store) *UserIdentityRepo { return &UserIdentityRepo{s} }

var _ repository.UserIdentityRepository = (*UserIdentityRepo)(nil)

func (r *UserIdentityRepo) Create(ctx context.Context, i *domain.UserIdentity) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO user_identities (id, user_id, provider, subject, email, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		i.ID, i.UserID, i.Provider, i.Subject, i.Email, i.CreatedAt)
	if err != nil {
		if isUnique(err) {
			return domain.ErrIdentityLinked
		}
		return err
	}
	return nil
}

func (r *UserIdentityRepo) GetByProviderSubject(ctx context.Context, provider, subject string) (*domain.UserIdentity, error) {
	var i domain.UserIdentity
	err := r.q(ctx).QueryRow(ctx, `
		SELECT id, user_id, provider, subject, email, created_at
		FROM user_identities WHERE provider=$1 AND subject=$2`, provider, subject).
		Scan(&i.ID, &i.UserID, &i.Provider, &i.Subject, &i.Email, &i.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &i, nil
}

func (r *UserIdentityRepo) ListByUser(ctx context.Context, userID uuid.UUID) ([]domain.UserIdentity, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id, user_id, provider, subject, email, created_at
		FROM user_identities WHERE user_id=$1 ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.UserIdentity{}
	for rows.Next() {
		var i domain.UserIdentity
		if err := rows.Scan(&i.ID, &i.UserID, &i.Provider, &i.Subject, &i.Email, &i.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (r *UserIdentityRepo) DeleteByProviderForUser(ctx context.Context, userID uuid.UUID, provider string) error {
	ct, err := r.q(ctx).Exec(ctx,
		`DELETE FROM user_identities WHERE user_id=$1 AND provider=$2`, userID, provider)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
