package middleware

import (
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/Elissa-DI/tavola/config"
)

// IdempotencyStore dedups mutating requests carrying an Idempotency-Key.
//
// STUB: replace with your real Redis-backed store.
type IdempotencyStore struct {
	rdb *redis.Client
	cfg *config.Config
}

// NewIdempotencyStore constructs the store. rdb may be nil (Redis disabled).
func NewIdempotencyStore(rdb *redis.Client, cfg *config.Config) *IdempotencyStore {
	return &IdempotencyStore{rdb: rdb, cfg: cfg}
}

// Idempotency dedups mutations by the Idempotency-Key header. FAILS OPEN when
// Redis is unavailable. [P2]
func (s *IdempotencyStore) Idempotency(_ *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.rdb == nil {
			c.Next() // fail-open
			return
		}
		// TODO: store/lookup the key; replay the stored response on a repeat.
		c.Next()
	}
}
