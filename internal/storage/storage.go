// Package storage keeps uploaded files in an S3-compatible object store. The
// bucket stays private: files leave it only through the API.
package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/Elissa-DI/tavola/config"
)

// ErrNotFound signals that no object exists under the key.
var ErrNotFound = errors.New("storage: object not found")

// Object is a stored file being read. The caller closes Body.
type Object struct {
	Body        io.ReadCloser
	ContentType string
	Size        int64
	ETag        string
}

// Store is the object store as the services see it.
type Store interface {
	Put(ctx context.Context, key, contentType string, body io.Reader, size int64) error
	Get(ctx context.Context, key string) (*Object, error)
	// Delete removes one object. Deleting a missing object is not an error.
	Delete(ctx context.Context, key string) error
}

// S3 is a Store backed by MinIO or any S3-compatible service.
type S3 struct {
	client *minio.Client
	bucket string

	mu    sync.Mutex
	ready bool
}

var _ Store = (*S3)(nil)

// NewS3 builds the client. It does not touch the network, so an object store
// that is down never stops the API from booting.
func NewS3(cfg config.StorageConfig) (*S3, error) {
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:      credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure:     cfg.UseSSL,
		MaxRetries: 2,
	})
	if err != nil {
		return nil, err
	}
	return &S3{client: client, bucket: cfg.Bucket}, nil
}

// ensureBucket creates the bucket when it is missing, once per process. An
// existing bucket and its policy are left exactly as they are.
func (s *S3) ensureBucket(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ready {
		return nil
	}
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return err
	}
	if !exists {
		err := s.client.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{})
		// Another instance may have created it in the meantime.
		if err != nil && minio.ToErrorResponse(err).Code != "BucketAlreadyOwnedByYou" {
			return err
		}
	}
	s.ready = true
	return nil
}

// Put stores one object.
func (s *S3) Put(ctx context.Context, key, contentType string, body io.Reader, size int64) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := s.ensureBucket(ctx); err != nil {
		return err
	}
	_, err := s.client.PutObject(ctx, s.bucket, key, body, size, minio.PutObjectOptions{ContentType: contentType})
	return err
}

// Get opens one object for reading.
func (s *S3) Get(ctx context.Context, key string) (*Object, error) {
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, notFound(err)
	}
	info, err := obj.Stat() // GetObject is lazy; this is where a miss surfaces
	if err != nil {
		_ = obj.Close()
		return nil, notFound(err)
	}
	return &Object{Body: obj, ContentType: info.ContentType, Size: info.Size, ETag: info.ETag}, nil
}

// Delete removes one object.
func (s *S3) Delete(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
}

func notFound(err error) error {
	if minio.ToErrorResponse(err).StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	return err
}
