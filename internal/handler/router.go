package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/middleware"
)

// SetupRoutes applies the env-appropriate global middleware preset and registers
// all routes. rdb may be nil when Redis is disabled.
func SetupRoutes(router *gin.Engine, h *Handlers, cfg *config.Config, rdb *redis.Client) {
	// 1. Global middleware preset (returns a SessionManager for secure groups).
	sm := middleware.SelectPreset(cfg.App.Env)(router, cfg, rdb)
	_ = sm // used by secured groups as features are added

	// 2. Infrastructure endpoints (outside auth).
	router.GET("/health", h.Health.Check)
	// Swagger is wired once docs are generated (`make swag`):
	//   router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	// 3. Versioned API.
	v1 := router.Group("/api/v1")
	{
		_ = v1 // feature groups are added here, e.g.:
		//
		// auth := v1.Group("/auth")
		// auth.POST("/login", middleware.RateLimit(rdb, middleware.LoginLimiter), h.Auth.Login)
		//
		// restaurants := v1.Group("/restaurants")
		// middleware.SecureGroup(restaurants, cfg, sm)
		//
		// admin := v1.Group("/admin")
		// admin.Use(middleware.Auth(cfg), middleware.RequireRole("owner", "admin"))
	}
}
