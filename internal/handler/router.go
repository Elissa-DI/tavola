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
	// Swagger UI (generated with `make swag`). Served only when docs are present.
	registerSwagger(router)

	// When the database is disabled the feature handlers are nil; only /health
	// (and swagger, if generated) is served. This keeps the API bootable standalone.
	if h.Auth == nil {
		return
	}

	v1 := router.Group("/api/v1")

	// --- Platform super-admin (Tavola staff) ---
	platform := v1.Group("/platform")
	{
		platform.POST("/auth/login", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), h.Platform.Login)
		platform.POST("/auth/refresh", h.Platform.Refresh)

		psec := platform.Group("")
		psec.Use(middleware.PlatformAuth(cfg, deps.PlatformSessions))
		{
			// Always reachable so a bootstrapped admin can resolve a temp password.
			psec.POST("/auth/logout", h.Platform.Logout)
			psec.POST("/auth/change-password", h.Platform.ChangePassword)

			pg := psec.Group("")
			pg.Use(middleware.RequirePasswordChanged())
			{
				pg.POST("/venues", h.Platform.CreateVenue)
				pg.GET("/venues", h.Platform.ListVenues)
				pg.PATCH("/venues/:id/status", h.Platform.SetVenueStatus)
			}
		}
	}

	// --- Venue auth (public) ---
	auth := v1.Group("/auth")
	{
		auth.POST("/login", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), h.Auth.Login)
		auth.POST("/refresh", h.Auth.Refresh)
		auth.POST("/forgot-password", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), h.Auth.ForgotPassword)
		auth.POST("/reset-password", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), h.Auth.ResetPassword)
		// Second-factor exchange: finishes a login that returned an MFA challenge.
		auth.POST("/mfa/verify", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), h.Auth.MFAVerify)
		// Email verification is consumed by a public token link.
		if h.Verification != nil {
			auth.POST("/verify-email", h.Verification.Confirm)
		}
		// Federated sign-in (Google/Apple), wired only when a provider is configured.
		if h.OAuth != nil {
			auth.POST("/oauth/signin", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), h.OAuth.SignIn)
		}
	}

	// --- Venue authenticated (JWT + session revocation) ---
	secured := v1.Group("")
	middleware.SecureGroup(secured, cfg, sm)
	{
		// Reachable even while a temporary password is unchanged, so the user has
		// a path to resolve it.
		secured.POST("/auth/logout", h.Auth.Logout)
		secured.GET("/auth/me", h.Auth.Me)
		secured.POST("/auth/change-password", h.Auth.ChangePassword)

		// Everything else requires the temporary password to be changed first.
		gated := secured.Group("")
		gated.Use(middleware.RequirePasswordChanged())
		{
			// MFA enrollment & management for the signed-in user.
			if h.MFA != nil {
				gated.GET("/auth/mfa", h.MFA.Status)
				gated.POST("/auth/mfa/setup", h.MFA.Setup)
				gated.POST("/auth/mfa/confirm", h.MFA.Confirm)
				gated.DELETE("/auth/mfa", h.MFA.Disable)
				gated.POST("/auth/mfa/recovery-codes", h.MFA.RegenerateRecoveryCodes)
			}
			// Email verification request (consumption is public, above).
			if h.Verification != nil {
				gated.POST("/auth/verify-email/send", h.Verification.Send)
			}
			// Linked third-party identities for the signed-in user.
			if h.OAuth != nil {
				gated.GET("/auth/oauth/identities", h.OAuth.ListIdentities)
				gated.POST("/auth/oauth/identities", h.OAuth.LinkIdentity)
				gated.DELETE("/auth/oauth/identities/:provider", h.OAuth.UnlinkIdentity)
			}

			gated.GET("/me/notifications", h.Notifications.Feed)
			gated.POST("/me/notifications/:id/read", h.Notifications.MarkRead)

			gated.GET("/account/sessions", h.Account.ListSessions)
			gated.DELETE("/account/sessions", h.Account.RevokeOtherSessions)
			gated.DELETE("/account/sessions/:id", h.Account.RevokeSession)
			gated.DELETE("/account", h.Account.DeleteAccount)

			gated.GET("/roles", middleware.RequirePermission(domain.PermRolesView), h.Role.List)
			gated.POST("/roles", middleware.RequirePermission(domain.PermRolesManage), h.Role.Create)

			gated.GET("/users", middleware.RequirePermission(domain.PermUsersView), h.Users.ListStaff)
			gated.POST("/users", middleware.RequirePermission(domain.PermUsersManage), h.Users.CreateStaff)
			gated.PATCH("/users/:id/status", middleware.RequirePermission(domain.PermUsersManage), h.Users.SetStatus)
			gated.DELETE("/users/:id", middleware.RequirePermission(domain.PermUsersManage), h.Users.Remove)
		}
	}
}
