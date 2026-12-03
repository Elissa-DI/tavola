package middleware

import (
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/Elissa-DI/tavola/config"
)

// SessionManager provides server-side session tracking so tokens can be
// revoked (logout, password change, admin kill). Backed by Redis.
//
// STUB: replace with your real implementation. The zero behavior treats every
// non-revoked token as valid.
type SessionManager struct {
	rdb *redis.Client
	cfg *config.Config
}

// NewSessionManager constructs a SessionManager. rdb may be nil (Redis disabled).
func NewSessionManager(rdb *redis.Client, cfg *config.Config) *SessionManager {
	return &SessionManager{rdb: rdb, cfg: cfg}
}

// IsRevoked reports whether a session/token id has been revoked. With Redis
// unavailable it fails open (returns false) so the API stays up.
func (s *SessionManager) IsRevoked(_ *gin.Context, _ string) bool {
	// TODO: check a Redis revocation set keyed by jti/session id.
	return false
}

// EnhancedAuth runs JWT validation (fail-closed) and then a server-side session
// revocation check (fail-open if Redis is down). [P1]
func EnhancedAuth(cfg *config.Config, sm *SessionManager) gin.HandlerFunc {
	jwtAuth := Auth(cfg)
	return func(c *gin.Context) {
		jwtAuth(c)
		if c.IsAborted() {
			return
		}
		if sm != nil {
			if uid, ok := c.Get(UserIDKey); ok {
				if sm.IsRevoked(c, uid.(string)) {
					c.AbortWithStatus(401)
					return
				}
			}
		}
		c.Next()
	}
}
