package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// MaxImageBytes caps one uploaded image.
const MaxImageBytes = 5 << 20

// ErrStorageUnavailable signals that uploads cannot be served: storage is not
// configured, or the object store did not answer.
var ErrStorageUnavailable = errors.New("image storage is unavailable")

// Upload is one image a venue put in object storage. The row exists before the
// object does, so nothing can sit in the bucket unaccounted for.
type Upload struct {
	ID          uuid.UUID
	VenueID     uuid.UUID
	Key         string
	ContentType string
	SizeBytes   int64
	UploadedBy  *uuid.UUID
	CreatedAt   time.Time
}
