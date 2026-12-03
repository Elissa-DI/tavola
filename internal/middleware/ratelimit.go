package middleware

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// Limiter describes a named rate-limit policy (requests per window).
type Limiter struct {
	Name   string
	Limit  int
	Window time.Duration
}

// Named limiters for abuse-prone routes. Tune per route.
var (
	LoginLimiter  = Limiter{Name: "login", Limit: 5, Window: time.Minute}
	SearchLimiter = Limiter{Name: "search", Limit: 60, Window: time.Minute}
	AILimiter     = Limiter{Name: "ai", Limit: 20, Window: time.Minute}
)

// RateLimit enforces a Redis sliding-window limit per client. It FAILS OPEN:
// when rdb is nil or Redis errors, the request is allowed through. [P2]
//
// STUB: the real implementation should use a sliding-window (sorted set) or
// token-bucket algorithm. This version is a safe pass-through scaffold.
func RateLimit(rdb *redis.Client, _ Limiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if rdb == nil {
			c.Next() // fail-open: no Redis, no limiting
			return
		}
		// TODO: implement sliding-window check keyed by limiter.Name + client IP/user.
		c.Next()
	}
}
