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

	// --- Public guest surface (no auth, read-only) ---
	if h.Public != nil {
		pub := v1.Group("/public")
		pub.GET("/venues/:slug/menu", h.Public.Menu)
		pub.GET("/venues/:slug/tables/:code", h.Public.ResolveTable)
		// Guest "call a waiter" — unauthenticated, so rate-limited per client.
		pub.POST("/venues/:slug/tables/:code/call-waiter",
			middleware.RateLimit(deps.Redis, middleware.PublicLimiter), h.Public.CallWaiter)
	}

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

			// Stations.
			if h.Stations != nil {
				gated.GET("/stations", middleware.RequirePermission(domain.PermStationsView), h.Stations.List)
				gated.POST("/stations", middleware.RequirePermission(domain.PermStationsManage), h.Stations.Create)
				gated.PUT("/stations/:id", middleware.RequirePermission(domain.PermStationsManage), h.Stations.Update)
				gated.DELETE("/stations/:id", middleware.RequirePermission(domain.PermStationsManage), h.Stations.Delete)
			}
			// Menu (categories + items).
			if h.Menu != nil {
				gated.GET("/menu/categories", middleware.RequirePermission(domain.PermMenuView), h.Menu.ListCategories)
				gated.POST("/menu/categories", middleware.RequirePermission(domain.PermMenuManage), h.Menu.CreateCategory)
				gated.PUT("/menu/categories/:id", middleware.RequirePermission(domain.PermMenuManage), h.Menu.UpdateCategory)
				gated.DELETE("/menu/categories/:id", middleware.RequirePermission(domain.PermMenuManage), h.Menu.DeleteCategory)
				gated.GET("/menu/items", middleware.RequirePermission(domain.PermMenuView), h.Menu.ListItems)
				gated.GET("/menu/items/:id", middleware.RequirePermission(domain.PermMenuView), h.Menu.GetItem)
				gated.POST("/menu/items", middleware.RequirePermission(domain.PermMenuManage), h.Menu.CreateItem)
				gated.PUT("/menu/items/:id", middleware.RequirePermission(domain.PermMenuManage), h.Menu.UpdateItem)
				gated.DELETE("/menu/items/:id", middleware.RequirePermission(domain.PermMenuManage), h.Menu.DeleteItem)
			}
			// Tables / rooms.
			if h.Tables != nil {
				gated.GET("/tables", middleware.RequirePermission(domain.PermTablesView), h.Tables.List)
				gated.POST("/tables", middleware.RequirePermission(domain.PermTablesManage), h.Tables.Create)
				gated.PUT("/tables/:id", middleware.RequirePermission(domain.PermTablesManage), h.Tables.Update)
				gated.PUT("/tables/:id/state", middleware.RequirePermission(domain.PermTablesManage), h.Tables.SetState)
				gated.POST("/tables/:id/release", middleware.RequirePermission(domain.PermTablesManage), h.Tables.Release)
				gated.DELETE("/tables/:id", middleware.RequirePermission(domain.PermTablesManage), h.Tables.Delete)
			}
			// Orders engine: orders, station tickets, and waiter dispatch.
			if h.Orders != nil {
				gated.POST("/orders", middleware.RequirePermission(domain.PermOrdersCreate), h.Orders.Create)
				gated.GET("/orders", middleware.RequirePermission(domain.PermOrdersView), h.Orders.List)
				gated.GET("/orders/:id", middleware.RequirePermission(domain.PermOrdersView), h.Orders.Get)
				gated.POST("/orders/:id/cancel", middleware.RequirePermission(domain.PermOrdersCancel), h.Orders.Cancel)
				gated.GET("/tickets", middleware.RequirePermission(domain.PermOrdersView), h.Orders.ListTickets)
				gated.PATCH("/tickets/:id/status", middleware.RequirePermission(domain.PermOrdersUpdate), h.Orders.SetTicketStatus)
				gated.PATCH("/tickets/:id/serve-timing", middleware.RequirePermission(domain.PermOrdersUpdate), h.Orders.SetServeTiming)
				gated.PUT("/me/waiter-availability", middleware.RequirePermission(domain.PermOrdersUpdate), h.Orders.SetWaiterAvailability)
				gated.GET("/me/tickets", middleware.RequirePermission(domain.PermOrdersUpdate), h.Orders.MyTickets)
				// Call-a-waiter management (raised by guests from the QR surface).
				gated.GET("/calls", middleware.RequirePermission(domain.PermOrdersView), h.Orders.ListCalls)
				gated.GET("/me/calls", middleware.RequirePermission(domain.PermOrdersUpdate), h.Orders.MyCalls)
				gated.POST("/calls/:id/acknowledge", middleware.RequirePermission(domain.PermOrdersUpdate), h.Orders.AcknowledgeCall)
				gated.POST("/calls/:id/resolve", middleware.RequirePermission(domain.PermOrdersUpdate), h.Orders.ResolveCall)
			}
			// Invoices & payments: bill an order, settle via a provider, refund, receipts.
			if h.Invoices != nil {
				gated.POST("/invoices", middleware.RequirePermission(domain.PermInvoicesManage), h.Invoices.Create)
				gated.GET("/invoices", middleware.RequirePermission(domain.PermInvoicesView), h.Invoices.List)
				gated.GET("/invoices/:id", middleware.RequirePermission(domain.PermInvoicesView), h.Invoices.Get)
				gated.GET("/invoices/:id/receipt.pdf", middleware.RequirePermission(domain.PermInvoicesView), h.Invoices.DownloadReceipt)
				gated.POST("/invoices/:id/receipt", middleware.RequirePermission(domain.PermInvoicesView), h.Invoices.SendReceipt)
				gated.PATCH("/invoices/:id/charges", middleware.RequirePermission(domain.PermInvoicesManage), h.Invoices.SetCharges)
				gated.POST("/invoices/:id/void", middleware.RequirePermission(domain.PermInvoicesManage), h.Invoices.Void)
				gated.POST("/invoices/:id/pay", middleware.RequirePermission(domain.PermInvoicesManage), h.Invoices.Pay)
				gated.POST("/invoices/:id/refund", middleware.RequirePermission(domain.PermInvoicesRefund), h.Invoices.Refund)
			}
			// Loyalty & guest lifecycle: programs, promotions, guests, redemptions.
			if h.Loyalty != nil {
				view := middleware.RequirePermission(domain.PermLoyaltyView)
				cfg := middleware.RequirePermission(domain.PermLoyaltyConfigure)
				billing := middleware.RequirePermission(domain.PermInvoicesManage)

				gated.GET("/loyalty/settings", view, h.Loyalty.GetSettings)
				gated.PUT("/loyalty/settings", cfg, h.Loyalty.SaveSettings)

				gated.GET("/loyalty/programs", view, h.Loyalty.ListPrograms)
				gated.POST("/loyalty/programs", cfg, h.Loyalty.CreateProgram)
				gated.GET("/loyalty/programs/:id", view, h.Loyalty.GetProgram)
				gated.PUT("/loyalty/programs/:id", cfg, h.Loyalty.UpdateProgram)
				gated.PATCH("/loyalty/programs/:id/active", cfg, h.Loyalty.SetProgramActive)
				gated.DELETE("/loyalty/programs/:id", cfg, h.Loyalty.DeleteProgram)

				gated.GET("/loyalty/promotions", view, h.Loyalty.ListPromotions)
				gated.POST("/loyalty/promotions", cfg, h.Loyalty.CreatePromotion)
				gated.PUT("/loyalty/promotions/:id", cfg, h.Loyalty.UpdatePromotion)
				gated.DELETE("/loyalty/promotions/:id", cfg, h.Loyalty.DeletePromotion)
				// Applying a discount to a bill is a billing action.
				gated.POST("/loyalty/promotions/apply", billing, h.Loyalty.ApplyPromotion)
				gated.POST("/loyalty/invoices/:id/auto-discount", billing, h.Loyalty.AutoDiscount)

				gated.GET("/loyalty/guests", view, h.Loyalty.ListGuests)
				gated.POST("/loyalty/guests", cfg, h.Loyalty.CreateGuest)
				gated.GET("/loyalty/guests/:id", view, h.Loyalty.GetGuest)
				gated.PUT("/loyalty/guests/:id", cfg, h.Loyalty.UpdateGuest)
				gated.DELETE("/loyalty/guests/:id", cfg, h.Loyalty.DeleteGuest)
				gated.GET("/loyalty/guests/:id/rewards", view, h.Loyalty.GuestRewards)
				gated.POST("/loyalty/guests/:id/redeem", cfg, h.Loyalty.Redeem)
			}
		}
	}
}
