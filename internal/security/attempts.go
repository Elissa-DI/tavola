// Package security holds cross-cutting abuse-protection helpers that sit
// between the HTTP layer and the services: failed-attempt tracking and the
// captcha-gating decision keyed by client identity (IP + device fingerprint).
package security

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

// AttemptTracker counts recent failed login attempts per client identity so the
// auth layer can demand a captcha once a threshold is crossed. It is backed by
// Redis and FAILS OPEN: if Redis is unavailable, it reports zero attempts and
// never forces a captcha, so an outage cannot lock everyone out. The hard
// per-account lockout (5 consecutive failures) is enforced separately in the
// database and does not depend on this.
type AttemptTracker struct {
	rdb    *redis.Client
	window time.Duration
}

// NewAttemptTracker constructs a tracker. rdb may be nil (fail-open).
func NewAttemptTracker(rdb *redis.Client, window time.Duration) *AttemptTracker {
	if window <= 0 {
		window = 15 * time.Minute
	}
	return &AttemptTracker{rdb: rdb, window: window}
}

func key(identity string) string { return "login:fail:" + identity }

// Count returns the number of recent failures recorded for identity.
func (t *AttemptTracker) Count(ctx context.Context, identity string) int {
	if t == nil || t.rdb == nil || identity == "" {
		return 0
	}
	n, err := t.rdb.Get(ctx, key(identity)).Int()
	if err != nil {
		if err != redis.Nil {
			log.Warn().Err(err).Msg("attempt tracker: read failed (fail-open)")
		}
		return 0
	}
	return n
}

// Fail records a failed attempt and returns the new count.
func (t *AttemptTracker) Fail(ctx context.Context, identity string) int {
	if t == nil || t.rdb == nil || identity == "" {
		return 0
	}
	pipe := t.rdb.TxPipeline()
	incr := pipe.Incr(ctx, key(identity))
	pipe.Expire(ctx, key(identity), t.window)
	if _, err := pipe.Exec(ctx); err != nil {
		log.Warn().Err(err).Msg("attempt tracker: increment failed (fail-open)")
		return 0
	}
	return int(incr.Val())
}

// Reset clears the failure counter for identity (called on a successful login).
func (t *AttemptTracker) Reset(ctx context.Context, identity string) {
	if t == nil || t.rdb == nil || identity == "" {
		return
	}
	if err := t.rdb.Del(ctx, key(identity)).Err(); err != nil {
		log.Warn().Err(err).Msg("attempt tracker: reset failed")
	}
}

// Identity builds the tracking key from a client IP and device fingerprint. The
// fingerprint is supplied by the frontend; combining the two means a botnet
// rotating IPs but reusing a fingerprint, or one IP spoofing many fingerprints,
// still converges on a captcha requirement.
func Identity(ip, fingerprint string) string {
	if fingerprint == "" {
		return ip
	}
	return fmt.Sprintf("%s|%s", ip, fingerprint)
}
