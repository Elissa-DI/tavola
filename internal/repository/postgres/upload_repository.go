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

// UploadRepo is the Postgres implementation of repository.UploadRepository.
type UploadRepo struct{ *Store }

// NewUploadRepo constructs an UploadRepo.
func NewUploadRepo(s *Store) *UploadRepo { return &UploadRepo{s} }

var _ repository.UploadRepository = (*UploadRepo)(nil)

func (r *UploadRepo) Create(ctx context.Context, u *domain.Upload) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO uploads (id, venue_id, object_key, content_type, size_bytes, uploaded_by, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		u.ID, u.VenueID, u.Key, u.ContentType, u.SizeBytes, u.UploadedBy, u.CreatedAt)
	return err
}

func (r *UploadRepo) Delete(ctx context.Context, venueID uuid.UUID, key string) error {
	_, err := r.q(ctx).Exec(ctx, `DELETE FROM uploads WHERE venue_id=$1 AND object_key=$2`, venueID, key)
	return err
}

func (r *UploadRepo) LockForUse(ctx context.Context, venueID uuid.UUID, key string) error {
	return r.lock(ctx, "FOR SHARE", venueID, key)
}

func (r *UploadRepo) LockForRemoval(ctx context.Context, venueID uuid.UUID, key string) error {
	return r.lock(ctx, "FOR UPDATE", venueID, key)
}

func (r *UploadRepo) lock(ctx context.Context, mode string, venueID uuid.UUID, key string) error {
	var id uuid.UUID
	err := r.q(ctx).QueryRow(ctx,
		`SELECT id FROM uploads WHERE venue_id=$1 AND object_key=$2 `+mode, venueID, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func (r *UploadRepo) InUse(ctx context.Context, venueID uuid.UUID, imagePath string) (bool, error) {
	var used bool
	err := r.q(ctx).QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM menu_items WHERE venue_id=$1 AND image_url=$2)`,
		venueID, imagePath).Scan(&used)
	return used, err
}

func (r *UploadRepo) ListUnused(ctx context.Context, pathPrefix string, cutoff time.Time, limit int) ([]domain.Upload, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT u.venue_id, u.object_key FROM uploads u
		WHERE u.created_at < $1 AND NOT EXISTS (
			SELECT 1 FROM menu_items i WHERE i.venue_id = u.venue_id AND i.image_url = $2 || u.object_key)
		ORDER BY u.created_at LIMIT $3`, cutoff, pathPrefix, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Upload
	for rows.Next() {
		var u domain.Upload
		if err := rows.Scan(&u.VenueID, &u.Key); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
