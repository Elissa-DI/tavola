package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/storage"
)

type fakeUploads struct {
	rows map[string]bool // object keys on record
	used map[string]bool // image paths some dish shows
}

func (f *fakeUploads) Create(_ context.Context, u *domain.Upload) error {
	f.rows[u.Key] = true
	return nil
}
func (f *fakeUploads) Delete(_ context.Context, _ uuid.UUID, key string) error {
	delete(f.rows, key)
	return nil
}
func (f *fakeUploads) LockForUse(_ context.Context, _ uuid.UUID, key string) error {
	if !f.rows[key] {
		return domain.ErrNotFound
	}
	return nil
}
func (f *fakeUploads) LockForRemoval(ctx context.Context, v uuid.UUID, key string) error {
	return f.LockForUse(ctx, v, key)
}
func (f *fakeUploads) InUse(_ context.Context, _ uuid.UUID, path string) (bool, error) {
	return f.used[path], nil
}
func (f *fakeUploads) ListUnused(context.Context, string, time.Time, int) ([]domain.Upload, error) {
	return nil, nil
}

type fakeStore struct {
	storage.Store
	deleted []string
	err     error
}

func (f *fakeStore) Delete(_ context.Context, key string) error {
	if f.err == nil {
		f.deleted = append(f.deleted, key)
	}
	return f.err
}

type noTx struct{}

func (noTx) WithTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

func TestClaimImage(t *testing.T) {
	venue, other := uuid.New(), uuid.New()
	mine := menuPrefix + venue.String() + "/" + uuid.NewString()
	theirs := menuPrefix + other.String() + "/" + uuid.NewString()
	missing := menuPrefix + venue.String() + "/" + uuid.NewString()
	repo := &fakeUploads{rows: map[string]bool{mine: true, theirs: true}}
	const base = "https://cdn.example.com/media"
	s := NewUploadService(nil, repo, noTx{}, base)

	for _, c := range []struct {
		name, raw, current, want string
		ok                       bool
	}{
		{"none", "  ", "", "", true},
		{"own upload, path", mediaPath + mine, "", mediaPath + mine, true},
		{"own upload, public link", base + "/" + mine, "", mediaPath + mine, true},
		{"https link", "https://example.com/a.jpg", "", "https://example.com/a.jpg", true},
		{"unchanged older http link", "http://old.example.com/a.jpg", "http://old.example.com/a.jpg", "http://old.example.com/a.jpg", true},
		{"another venue's upload", mediaPath + theirs, "", "", false},
		{"another venue's upload, public link", base + "/" + theirs, "", "", false},
		{"own folder, no such upload", mediaPath + missing, "", "", false},
		{"path traversal", mediaPath + menuPrefix + venue.String() + "/../" + other.String(), "", "", false},
		{"http link", "http://example.com/a.jpg", "", "", false},
		{"script", "javascript:alert(1)", "", "", false},
		{"data url", "data:image/svg+xml,<svg/>", "", "", false},
		{"credentials in link", "https://user:pw@example.com/a.jpg", "", "", false},
		{"no host", "https:///a.jpg", "", "", false},
	} {
		got, err := s.Claim(context.Background(), venue, c.raw, c.current)
		if c.ok && (err != nil || got != c.want) {
			t.Errorf("%s: got (%q, %v), want %q", c.name, got, err, c.want)
		}
		if !c.ok && !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%s: want ErrInvalidInput, got (%q, %v)", c.name, got, err)
		}
	}
	if got := s.PublicURL(mediaPath + mine); got != base+"/"+mine {
		t.Errorf("PublicURL: got %q", got)
	}
}

func TestRemoveUnused(t *testing.T) {
	venue := uuid.New()
	key := menuPrefix + venue.String() + "/" + uuid.NewString()
	run := func(used bool, storeErr error) (*fakeUploads, *fakeStore, bool, error) {
		repo := &fakeUploads{rows: map[string]bool{key: true}, used: map[string]bool{mediaPath + key: used}}
		store := &fakeStore{err: storeErr}
		removed, err := NewUploadService(store, repo, noTx{}, "").removeUnused(context.Background(), venue, key)
		return repo, store, removed, err
	}

	if repo, store, removed, err := run(false, nil); err != nil || !removed || len(store.deleted) != 1 || repo.rows[key] {
		t.Errorf("unused image should be removed: removed=%v err=%v", removed, err)
	}
	if repo, store, removed, err := run(true, nil); err != nil || removed || len(store.deleted) != 0 || !repo.rows[key] {
		t.Errorf("an image in use must stay: removed=%v err=%v", removed, err)
	}
	// A failed delete keeps the record so the sweep can retry.
	if repo, _, removed, err := run(false, errors.New("down")); err == nil || removed || !repo.rows[key] {
		t.Errorf("failed delete: removed=%v err=%v", removed, err)
	}
}

func TestOwnKeyStaysInTheVenueFolder(t *testing.T) {
	venue := uuid.New()
	for _, saved := range []string{
		"", "https://example.com/x.png", mediaPath + "menu/" + uuid.NewString() + "/" + uuid.NewString(),
		mediaPath + "menu/" + venue.String() + "/", mediaPath + "menu/" + venue.String() + "/../../secret",
		mediaPath + "staff/" + venue.String() + "/" + uuid.NewString(),
	} {
		if key, ok := ownKey(venue, saved); ok {
			t.Errorf("%q must not resolve to a removable key, got %q", saved, key)
		}
	}
}
