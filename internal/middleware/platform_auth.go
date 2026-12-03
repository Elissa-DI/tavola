package middleware

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/pkg/jwt"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// PlatformSessionStore reports whether a platform-admin session is still active.
type PlatformSessionStore interface {
	IsActive(ctx context.Context, sessionID uuid.UUID) (bool, error)
}

// PlatformAuth validates a platform super-admin access token. It FAILS CLOSED on
// the token (any problem → 401) and additionally rejects a token that is not
// marked as a platform token, so a venue-user token can never reach platform
// routes. The session revocation check fails OPEN on a store error (the
// short-lived JWT remains the primary gate) but rejects an explicitly revoked
// session. [P1]
func PlatformAuth(cfg *config.Config, store PlatformSessionStore) gin.HandlerFunc {
	mgr := jwt.NewManager(cfg.JWT.Secret, cfg.JWT.Issuer, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL)
	return func(c *gin.Context) {
		raw := bearerToken(c)
		if raw == "" {
			response.Unauthorized(c, "missing or malformed authorization header")
			return
		}
		claims, err := mgr.Validate(raw)
		if err != nil || claims.Type != jwt.AccessToken || !claims.Platform {
			response.Unauthorized(c, "invalid or expired token")
			return
		}
		if store != nil && claims.SessionID != uuid.Nil {
			active, aerr := store.IsActive(c.Request.Context(), claims.SessionID)
			if aerr == nil && !active {
				response.Unauthorized(c, "session has been revoked")
				return
			}
		}
		c.Set(PlatformAdminIDKey, claims.UserID.String())
		c.Set(SessionIDKey, claims.SessionID.String())
		c.Set(MustChangeKey, claims.MustChange)
		c.Next()
	}
}
