package postgres

import (
	"context"
	"errors"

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

const userCols = `id, venue_id, email, password_hash, first_name, last_name, status, created_at, updated_at, deleted_at`

func (r *UserRepo) Create(ctx context.Context, u *domain.User) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO users (id, venue_id, email, password_hash, first_name, last_name, status, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		u.ID, u.VenueID, u.Email, u.PasswordHash, u.FirstName, u.LastName, u.Status, u.CreatedAt, u.UpdatedAt)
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
	var out []domain.User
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
		UPDATE users SET email=$3, password_hash=$4, first_name=$5, last_name=$6, status=$7, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		u.VenueID, u.ID, u.Email, u.PasswordHash, u.FirstName, u.LastName, u.Status)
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
		&u.LastName, &u.Status, &u.CreatedAt, &u.UpdatedAt, &u.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &u, nil
}
