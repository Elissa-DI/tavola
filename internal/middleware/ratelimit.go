package middleware

import (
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
}

// Named limiters for abuse-prone routes. Tune per route.
var (
	LoginLimiter  = Limiter{Name: "login", Limit: 10, Window: time.Minute}
	SearchLimiter = Limiter{Name: "search", Limit: 60, Window: time.Minute}
	AILimiter     = Limiter{Name: "ai", Limit: 20, Window: time.Minute}
	// PublicLimiter guards unauthenticated guest actions (e.g. call-a-waiter)
	// against spam from a single client.
	PublicLimiter = Limiter{Name: "public", Limit: 6, Window: time.Minute}
)

// RateLimit enforces a fixed-window limit per client, keyed by limiter name +
// client IP, using an atomic Redis INCR with a window expiry. It FAILS OPEN:
// when rdb is nil or Redis errors, the request is allowed through so an outage
// cannot take the API down. [P2]
func RateLimit(rdb *redis.Client, limiter Limiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if rdb == nil || limiter.Limit <= 0 {
			c.Next() // fail-open
			return
		}
		key := "ratelimit:" + limiter.Name + ":" + c.ClientIP()
		ctx := c.Request.Context()

		pipe := rdb.TxPipeline()
		incr := pipe.Incr(ctx, key)
		pipe.Expire(ctx, key, limiter.Window)
		if _, err := pipe.Exec(ctx); err != nil {
			log.Warn().Err(err).Str("limiter", limiter.Name).Msg("rate limit check failed (fail-open)")
			c.Next()
			return
		}
		count := incr.Val()
		if count > int64(limiter.Limit) {
			c.Header("Retry-After", strconv.Itoa(int(limiter.Window.Seconds())))
			response.TooManyRequests(c, "rate limit exceeded, please slow down")
			return
		}
		c.Next()
	}
}
