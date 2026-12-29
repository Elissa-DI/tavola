package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/internal/storage"
)

const (
	// mediaPath is where the API serves stored images. Dishes keep
	// mediaPath + key, so changing the public host never touches saved rows.
	mediaPath = "/api/v1/media/"
	// menuPrefix groups dish images; each venue has its own folder below it.
	menuPrefix = "menu/"
	// unusedUploadGrace leaves time to finish a form after picking an image.
	unusedUploadGrace = 24 * time.Hour
)

// UploadService stores venue images and removes the ones nothing uses. The
// store is nil when object storage is not configured.
type UploadService struct {
	store     storage.Store
	uploads   repository.UploadRepository
	tx        repository.Tx
	publicURL string
}

// NewUploadService constructs an UploadService. publicURL is the absolute base
// for image links, or empty for same-origin paths.
func NewUploadService(store storage.Store, uploads repository.UploadRepository, tx repository.Tx, publicURL string) *UploadService {
	return &UploadService{store: store, uploads: uploads, tx: tx, publicURL: publicURL}
}

// UploadedImage is what the client gets back: the URL to save on the dish.
type UploadedImage struct {
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
}

// SaveMenuImage validates an image by its bytes and stores it under the venue's
// own prefix with a server-generated name.
func (s *UploadService) SaveMenuImage(ctx context.Context, venueID uuid.UUID, userID *uuid.UUID, data []byte) (*UploadedImage, error) {
	if len(data) > domain.MaxImageBytes {
		return nil, fmt.Errorf("%w: the image is larger than %d MB", domain.ErrInvalidInput, domain.MaxImageBytes>>20)
	}
	contentType, err := storage.ImageType(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	if s.store == nil {
		return nil, domain.ErrStorageUnavailable
	}
	id := uuid.New()
	up := &domain.Upload{
		ID: id, VenueID: venueID, Key: menuPrefix + venueID.String() + "/" + id.String(),
		ContentType: contentType, SizeBytes: int64(len(data)), UploadedBy: userID, CreatedAt: time.Now().UTC(),
	}
	// Record first: if the process dies in between, the sweep still finds it.
	if err := s.uploads.Create(ctx, up); err != nil {
		return nil, err
	}
	if err := s.store.Put(ctx, up.Key, contentType, bytes.NewReader(data), up.SizeBytes); err != nil {
		log.Error().Err(err).Msg("image upload: object store refused the write")
		if derr := s.uploads.Delete(context.WithoutCancel(ctx), venueID, up.Key); derr != nil {
			log.Warn().Err(derr).Msg("image upload: could not remove the record of a failed upload")
		}
		return nil, domain.ErrStorageUnavailable
	}
	return &UploadedImage{URL: s.PublicURL(mediaPath + up.Key), ContentType: contentType, SizeBytes: up.SizeBytes}, nil
}

// OpenMenuImage reads one image back. The caller closes the body.
func (s *UploadService) OpenMenuImage(ctx context.Context, venueID, imageID uuid.UUID) (*storage.Object, error) {
	if s.store == nil {
		return nil, domain.ErrStorageUnavailable
	}
	obj, err := s.store.Get(ctx, menuPrefix+venueID.String()+"/"+imageID.String())
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return nil, domain.ErrNotFound
	case err != nil:
		log.Error().Err(err).Msg("image read failed")
		return nil, domain.ErrStorageUnavailable
	}
	return obj, nil
}

// PublicURL turns a saved image reference into the link clients load.
func (s *UploadService) PublicURL(saved string) string {
	if key, ok := strings.CutPrefix(saved, mediaPath); ok && s.publicURL != "" {
		return s.publicURL + "/" + key
	}
	return saved
}

// savedForm is the inverse of PublicURL.
func (s *UploadService) savedForm(raw string) string {
	raw = strings.TrimSpace(raw)
	if s.publicURL != "" {
		if key, ok := strings.CutPrefix(raw, s.publicURL+"/"); ok {
			return mediaPath + key
		}
	}
	return raw
}

// ownKey returns the object key when saved is an image in the venue's folder.
func ownKey(venueID uuid.UUID, saved string) (string, bool) {
	key, ok := strings.CutPrefix(saved, mediaPath)
	if !ok {
		return "", false
	}
	name, ok := strings.CutPrefix(key, menuPrefix+venueID.String()+"/")
	if !ok {
		return "", false
	}
	id, err := uuid.Parse(name)
	return key, err == nil && id.String() == name
}

// Claim checks an image reference a client wants to save and returns the form to
// store: one of the venue's own uploads, an https link, or nothing. A reference
// equal to current is kept as it is. Call it inside the Tx that saves the row.
func (s *UploadService) Claim(ctx context.Context, venueID uuid.UUID, raw, current string) (string, error) {
	saved := s.savedForm(raw)
	if saved == "" || saved == s.savedForm(current) {
		return saved, nil
	}
	if strings.HasPrefix(saved, mediaPath) {
		key, ok := ownKey(venueID, saved)
		if ok {
			err := s.uploads.LockForUse(ctx, venueID, key)
			if err == nil {
				return saved, nil
			}
			if !errors.Is(err, domain.ErrNotFound) {
				return "", err
			}
		}
		return "", fmt.Errorf("%w: the image was not found, upload it again", domain.ErrInvalidInput)
	}
	u, err := url.Parse(saved)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", fmt.Errorf("%w: the image must be an upload or an https link", domain.ErrInvalidInput)
	}
	return saved, nil
}

// Release removes an image that was just replaced or taken off, in the
// background. It never touches links, other venues' files or images another dish
// still uses. A failure is only logged: the sweep tries again later.
func (s *UploadService) Release(ctx context.Context, venueID uuid.UUID, image string) {
	key, ok := ownKey(venueID, s.savedForm(image))
	if !ok || s.store == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		if _, err := s.removeUnused(ctx, venueID, key); err != nil {
			log.Warn().Err(err).Str("venue", venueID.String()).Msg("image cleanup failed, will retry")
		}
	}()
}

// removeUnused deletes the object and its record unless something uses it.
func (s *UploadService) removeUnused(ctx context.Context, venueID uuid.UUID, key string) (bool, error) {
	removed := false
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.uploads.LockForRemoval(ctx, venueID, key); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return nil // already gone
			}
			return err
		}
		// Checked after the lock, so a save that was in flight is visible now.
		used, err := s.uploads.InUse(ctx, venueID, mediaPath+key)
		if err != nil || used {
			return err
		}
		// Object first: if this fails the record survives and the sweep retries.
		if err := s.store.Delete(ctx, key); err != nil {
			return err
		}
		removed = true
		return s.uploads.Delete(ctx, venueID, key)
	})
	return removed && err == nil, err
}

// SweepUnused removes images that were uploaded but never saved on a dish.
// Driven by the scheduler; returns the number removed.
func (s *UploadService) SweepUnused(ctx context.Context) (int, error) {
	if s.store == nil {
		return 0, nil
	}
	stale, err := s.uploads.ListUnused(ctx, mediaPath, time.Now().UTC().Add(-unusedUploadGrace), 500)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, u := range stale {
		removed, err := s.removeUnused(ctx, u.VenueID, u.Key)
		if err != nil {
			return n, err // the store is probably down; the next run continues
		}
		if removed {
			n++
		}
	}
	return n, nil
}
