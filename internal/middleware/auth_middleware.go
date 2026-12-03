package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/pkg/jwt"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// Auth validates the Bearer access token and sets user_id, user_role and
// restaurant_id on the context. It FAILS CLOSED: any problem aborts with 401.
// [P1]
func Auth(cfg *config.Config) gin.HandlerFunc {
	mgr := jwt.NewManager(cfg.JWT.Secret, cfg.JWT.Issuer, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL)
	return func(c *gin.Context) {
		raw := bearerToken(c)
		if raw == "" {
			response.Unauthorized(c, "missing or malformed authorization header")
			return
		}
		claims, err := mgr.Validate(raw)
		if err != nil || claims.Type != jwt.AccessToken {
			response.Unauthorized(c, "invalid or expired token")
			return
		}
		c.Set(UserIDKey, claims.UserID.String())
		c.Set(UserRoleKey, claims.Role)
		c.Set(RestaurantIDKey, claims.RestaurantID.String())
		c.Next()
	}
}

// RequireRole gates a route to the given roles. Auth must run first. [P1]
func RequireRole(roles ...string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(roles))
	for _, r := range roles {
		allowed[r] = struct{}{}
	}
	return func(c *gin.Context) {
		role, _ := c.Get(UserRoleKey)
		rs, _ := role.(string)
		if _, ok := allowed[rs]; !ok {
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
