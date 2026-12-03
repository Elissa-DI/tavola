package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/middleware"
)

// SetupRoutes applies the env-appropriate global middleware preset and registers
// all routes. deps carries optional runtime dependencies (Redis, audit, sessions).
func SetupRoutes(router *gin.Engine, h *Handlers, cfg *config.Config, deps middleware.Deps) {
	// 1. Global middleware preset (returns a SessionManager for secure groups).
	sm := middleware.SelectPreset(cfg.App.Env)(router, cfg, deps)

	// 2. Infrastructure endpoints (outside auth).
	router.GET("/health", h.Health.Check)
	// Swagger is wired once docs are generated (`make swag`):
	//   router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	// When the database is disabled the feature handlers are nil; only /health
	// is served. This keeps the API bootable standalone.
	if h.Auth == nil {
		return
	}

	// 3. Versioned API.
	v1 := router.Group("/api/v1")
	{
		// Public: onboarding + token endpoints. Login/register get rate limits
		// once Redis is enabled.
		auth := v1.Group("/auth")
		{
			auth.POST("/register", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), h.Auth.Register)
			auth.POST("/login", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), h.Auth.Login)
			auth.POST("/refresh", h.Auth.Refresh)
		}

		// Authenticated: JWT + server-side session revocation.
		secured := v1.Group("")
		middleware.SecureGroup(secured, cfg, sm)
		{
			secured.POST("/auth/logout", h.Auth.Logout)
			secured.GET("/auth/me", h.Auth.Me)

			secured.GET("/me/notifications", h.Notifications.Feed)
			secured.POST("/me/notifications/:id/read", h.Notifications.MarkRead)

			secured.GET("/roles", middleware.RequirePermission(domain.PermRolesView), h.Role.List)
			secured.POST("/roles", middleware.RequirePermission(domain.PermRolesManage), h.Role.Create)
		}
	}
}
