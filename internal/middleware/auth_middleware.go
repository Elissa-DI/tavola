package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/pkg/jwt"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// Auth validates the Bearer access token and populates the context with the
// user id, venue id, session id, roles and permission set. It FAILS CLOSED:
// any problem aborts with 401. [P1]
func Auth(cfg *config.Config) gin.HandlerFunc {
	mgr := jwt.NewManager(cfg.JWT.Secret, cfg.JWT.Issuer, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL)
	return func(c *gin.Context) {
		claims := authenticate(c, mgr)
		if claims == nil {
			return // authenticate already aborted
		}
		c.Next()
	}
}

// authenticate validates the token and sets context keys, or aborts with 401
// and returns nil. Shared by Auth and EnhancedAuth.
func authenticate(c *gin.Context, mgr *jwt.Manager) *jwt.Claims {
	raw := bearerToken(c)
	if raw == "" {
		response.Unauthorized(c, "missing or malformed authorization header")
		return nil
	}
	claims, err := mgr.Validate(raw)
	if err != nil || claims.Type != jwt.AccessToken {
		response.Unauthorized(c, "invalid or expired token")
		return nil
	}
	perms := make(map[string]struct{}, len(claims.Perms))
	for _, p := range claims.Perms {
		perms[p] = struct{}{}
	}
	c.Set(UserIDKey, claims.UserID.String())
	c.Set(VenueIDKey, claims.VenueID.String())
	c.Set(SessionIDKey, claims.SessionID.String())
	c.Set(UserRolesKey, claims.Roles)
	c.Set(UserPermsKey, perms)
	c.Set(MustChangeKey, claims.MustChange)
	return claims
}

// RequirePasswordChanged blocks a principal who still holds a temporary password
// from reaching protected routes. It must run after authentication. The caller
// exempts the change-password, logout and me endpoints so the user has a path to
// resolve the requirement. [P1]
func RequirePasswordChanged() gin.HandlerFunc {
	return func(c *gin.Context) {
		if mustChange, _ := c.Get(MustChangeKey); mustChange == true {
			response.Forbidden(c, "password change required before continuing")
			return
		}
		c.Next()
	}
}

// RequireRole gates a route to any of the given role names. Auth must run
// first. [P1]
func RequireRole(roles ...string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(roles))
	for _, r := range roles {
		allowed[r] = struct{}{}
	}
	return func(c *gin.Context) {
		userRoles, _ := c.Get(UserRolesKey)
		rs, _ := userRoles.([]string)
		for _, r := range rs {
			if _, ok := allowed[r]; ok {
				c.Next()
				return
			}
		}
		response.Forbidden(c, "insufficient role")
	}
}

// RequirePermission gates a route to holders of a specific permission code.
// Auth must run first. [P1]
func RequirePermission(code string) gin.HandlerFunc {
	return func(c *gin.Context) {
		perms, _ := c.Get(UserPermsKey)
		set, _ := perms.(map[string]struct{})
		if _, ok := set[code]; !ok {
			response.Forbidden(c, "insufficient permissions")
			return
		}
		c.Next()
	}
}

func bearerToken(c *gin.Context) string {
	h := c.GetHeader("Authorization")
	const prefix = "Bearer "
	if len(h) > len(prefix) && strings.EqualFold(h[:len(prefix)], prefix) {
		return strings.TrimSpace(h[len(prefix):])
	}
	return ""
}
