package middleware

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/pkg/jwt"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// SessionStore reports whether a session is still active (not revoked/expired).
// Implemented by the session repository. Nil disables revocation checks.
type SessionStore interface {
	IsActive(ctx context.Context, sessionID uuid.UUID) (bool, error)
}

// SessionManager backs server-side session validation so access tokens can be
// revoked (logout, password change, admin kill).
type SessionManager struct {
	store SessionStore
	cfg   *config.Config
}

// NewSessionManager constructs a SessionManager. store may be nil.
func NewSessionManager(store SessionStore, cfg *config.Config) *SessionManager {
	return &SessionManager{store: store, cfg: cfg}
}

// EnhancedAuth runs JWT validation (fail-closed) and then a session revocation
// check. The revocation layer fails OPEN: if the store errors, the request is
// allowed (the short-lived JWT remains the primary gate); only an explicitly
// revoked/expired session is rejected. [P1]
func EnhancedAuth(cfg *config.Config, sm *SessionManager) gin.HandlerFunc {
	mgr := jwt.NewManager(cfg.JWT.Secret, cfg.JWT.Issuer, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL)
	return func(c *gin.Context) {
		claims := authenticate(c, mgr)
		if claims == nil {
			return
		}
		if sm != nil && sm.store != nil && claims.SessionID != uuid.Nil {
			active, err := sm.store.IsActive(c.Request.Context(), claims.SessionID)
			if err == nil && !active {
				response.Unauthorized(c, "session has been revoked")
				return
			}
		}
		c.Next()
	}
}
