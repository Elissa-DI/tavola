package repository

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// UploadRepository records which venue owns each stored image.
type UploadRepository interface {
	Create(ctx context.Context, u *domain.Upload) error
	Delete(ctx context.Context, venueID uuid.UUID, key string) error
	// LockForUse holds the row until the surrounding Tx ends, so the image cannot
	// be removed while something starts using it. ErrNotFound when the venue has
	// no such upload.
	LockForUse(ctx context.Context, venueID uuid.UUID, key string) error
	// LockForRemoval is the exclusive counterpart: it waits for pending uses.
	LockForRemoval(ctx context.Context, venueID uuid.UUID, key string) error
	// InUse reports whether any dish, deleted ones included, still shows the image.
	InUse(ctx context.Context, venueID uuid.UUID, imagePath string) (bool, error)
	// ListUnused returns uploads older than cutoff that nothing refers to.
	// pathPrefix turns an object key into the image_url dishes store.
	ListUnused(ctx context.Context, pathPrefix string, cutoff time.Time, limit int) ([]domain.Upload, error)
}

// StarterRepository answers whether a venue's list is still empty.
type StarterRepository interface {
	Count(ctx context.Context, venueID uuid.UUID, kind domain.StarterKind) (int, error)
	// LockVenue blocks other inserts for the venue until the Tx ends. New rows
	// take a share lock on their venue through the foreign key, so a count taken
	// after this stays true until commit.
	LockVenue(ctx context.Context, venueID uuid.UUID) error
}
