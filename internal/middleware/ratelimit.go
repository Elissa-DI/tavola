package middleware

import (
	"math"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/pkg/response"
)

// Limiter describes a named rate-limit policy (requests per window).
type Limiter struct {
	Name   string
	Limit  int
	Window time.Duration
	// Key identifies who is being limited. Nil means the client IP.
	Key func(c *gin.Context) string
}

// Named limiters for abuse-prone routes. Tune per route.
var (
	LoginLimiter  = Limiter{Name: "login", Limit: 10, Window: time.Minute}
	SearchLimiter = Limiter{Name: "search", Limit: 60, Window: time.Minute}
	AILimiter     = Limiter{Name: "ai", Limit: 20, Window: time.Minute}
	// TableLimiter guards call-a-waiter. It counts per table, not per IP: every
	// guest on the venue's Wi-Fi shares one address, so an IP limit would let one
	// table lock out the whole room.
	TableLimiter = Limiter{Name: "table", Limit: 6, Window: time.Minute, Key: func(c *gin.Context) string {
		return c.Param("slug") + ":" + c.Param("code")
	}}
)

// RateLimit enforces a fixed-window limit per client, keyed by limiter name +
// client IP (or the limiter's own Key), using an atomic Redis INCR. The window
// starts at the first request and is not extended by later ones, so a blocked
// client that keeps trying is let back in on time. It FAILS OPEN:
// when rdb is nil or Redis errors, the request is allowed through so an outage
// cannot take the API down. [P2]
func RateLimit(rdb *redis.Client, limiter Limiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if rdb == nil || limiter.Limit <= 0 {
			c.Next() // fail-open
			return
		}
		who := c.ClientIP()
		if limiter.Key != nil {
			who = limiter.Key(c)
		}
		key := "ratelimit:" + limiter.Name + ":" + who
		ctx := c.Request.Context()

		pipe := rdb.TxPipeline()
		pipe.SetNX(ctx, key, 0, limiter.Window)
		incr := pipe.Incr(ctx, key)
		ttl := pipe.PTTL(ctx, key)
		if _, err := pipe.Exec(ctx); err != nil {
			log.Warn().Err(err).Str("limiter", limiter.Name).Msg("rate limit check failed (fail-open)")
			c.Next()
			return
		}
		count := incr.Val()
		if count > int64(limiter.Limit) {
			c.Header("Retry-After", strconv.Itoa(int(math.Ceil(ttl.Val().Seconds()))))
			response.TooManyRequests(c, "rate limit exceeded, please slow down")
			return
		}
		c.Next()
	}
}
