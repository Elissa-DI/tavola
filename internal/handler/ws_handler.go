package handler

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/middleware"
	"github.com/Elissa-DI/tavola/internal/realtime"
	"github.com/Elissa-DI/tavola/pkg/jwt"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// WSHandler upgrades authenticated clients to a WebSocket and registers them
// with the real-time hub so they receive live notifications. Because browsers
// cannot set an Authorization header on a WebSocket handshake, the access token
// is passed as the `token` query parameter and validated with the same JWT
// manager the normal auth middleware uses.
type WSHandler struct {
	hub      *realtime.Hub
	jwt      *jwt.Manager
	sessions middleware.SessionStore
	upgrader websocket.Upgrader
}

// NewWSHandler constructs a WSHandler. sessions may be nil to disable revocation
// checks, as in EnhancedAuth. allowedOrigins mirrors the configured CORS origins; dev (non-production) additionally permits the local Vite dev
// server. A "*" entry allows any origin.
func NewWSHandler(hub *realtime.Hub, mgr *jwt.Manager, sessions middleware.SessionStore, allowedOrigins []string, isProduction bool) *WSHandler {
	allowed := make(map[string]struct{}, len(allowedOrigins)+1)
	wildcard := false
	for _, o := range allowedOrigins {
		o = strings.TrimSpace(o)
		if o == "*" {
			wildcard = true
			continue
		}
		if o != "" {
			allowed[strings.ToLower(o)] = struct{}{}
		}
	}
	if !isProduction {
		allowed["http://localhost:5173"] = struct{}{}
		allowed["http://127.0.0.1:5173"] = struct{}{}
	}
	return &WSHandler{
		hub:      hub,
		jwt:      mgr,
		sessions: sessions,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				// Native/mobile clients send no Origin header; allow them.
				if origin == "" {
					return true
				}
				if wildcard {
					return true
				}
				u, err := url.Parse(origin)
				if err != nil {
					return false
				}
				// React Native on Android sends the API's own address as origin.
				if strings.EqualFold(u.Host, r.Host) {
					return true
				}
				_, ok := allowed[strings.ToLower(u.Scheme+"://"+u.Host)]
				return ok
			},
		},
	}
}

// Stream authenticates via the `token` query param, upgrades the connection and
// registers it with the hub keyed by the token's user id. It applies the same
// gates as the bearer routes: a valid venue access token, a live session, and no
// pending temporary-password change.
// @Summary  Real-time notification stream (WebSocket)
// @Tags     notifications
// @Param    token query string true "access token"
// @Success  101
// @Failure  401 {object} response.Response
// @Failure  403 {object} response.Response
// @Router   /ws [get]
func (h *WSHandler) Stream(c *gin.Context) {
	claims, err := h.jwt.Validate(c.Query("token"))
	if err != nil || claims.Type != jwt.AccessToken || claims.Platform {
		response.Unauthorized(c, "invalid or expired token")
		return
	}
	if !h.sessionActive(c.Request.Context(), claims.SessionID) {
		response.Unauthorized(c, "session has been revoked")
		return
	}
	if claims.MustChange {
		response.Forbidden(c, "password change required before continuing")
		return
	}

	ws, err := h.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		// Upgrade already wrote an error response.
		log.Debug().Err(err).Msg("websocket upgrade failed")
		return
	}
	auth := realtime.Auth{
		Alive:   func(ctx context.Context) bool { return h.sessionActive(ctx, claims.SessionID) },
		VenueID: claims.VenueID,
		Perms:   claims.Perms,
	}
	if claims.ExpiresAt != nil {
		auth.ExpiresAt = claims.ExpiresAt.Time
	}
	h.hub.Register(claims.UserID, ws, auth)
}

// sessionActive mirrors EnhancedAuth: it fails open on a store error (the
// short-lived token remains the primary gate) and rejects only a session known
// to be revoked or expired.
func (h *WSHandler) sessionActive(ctx context.Context, id uuid.UUID) bool {
	if h.sessions == nil || id == uuid.Nil {
		return true
	}
	active, err := h.sessions.IsActive(ctx, id)
	return err != nil || active
}
