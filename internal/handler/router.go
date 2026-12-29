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

	// --- Real-time notification stream (WebSocket) ---
	// Registered outside the standard bearer-header middleware: browsers cannot
	// set an Authorization header on a WS handshake, so the handler authenticates
	// from the `?token=<access_token>` query parameter instead.
	if h.WS != nil {
		v1.GET("/ws", h.WS.Stream)
	}

	// --- Public guest surface (no auth) ---
	if h.Public != nil {
		pub := v1.Group("/public")
		pub.Use(middleware.PublicVenue(h.Console.Venues.StatusBySlug))
		pub.GET("/venues/:slug/menu", h.Public.Menu)
		pub.GET("/venues/:slug/tables/:code", h.Public.ResolveTable)
		// Guest "call a waiter" — unauthenticated, so rate-limited per table.
		pub.POST("/venues/:slug/tables/:code/call-waiter",
			middleware.RateLimit(deps.Redis, middleware.TableLimiter), h.Public.CallWaiter)
		// Guest self-ordering and its tracking page.
		pub.POST("/venues/:slug/tables/:code/orders",
			middleware.RateLimit(deps.Redis, guestOrderLimiter), h.Public.PlaceOrder)
		pub.GET("/venues/:slug/orders/:token",
			middleware.RateLimit(deps.Redis, guestTrackLimiter), h.Public.TrackOrder)
		if h.Push != nil {
			pub.POST("/venues/:slug/orders/:token/devices",
				middleware.RateLimit(deps.Redis, guestDeviceLimiter), h.Push.RegisterGuestDevice)
		}
	}

	// Dish images: public and cacheable, they are shown on the guest menu.
	if h.Uploads != nil {
		v1.GET("/media/menu/:venue/:image", h.Uploads.ServeMenuImage)
	}

	// --- Platform super-admin (Tavola staff) ---
	platform := v1.Group("/platform")
	{
		platform.POST("/auth/login", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), h.Platform.Login)
		platform.POST("/auth/refresh", h.Platform.Refresh)
		platform.POST("/auth/set-password", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), h.Console.SetPassword)

		psec := platform.Group("")
		psec.Use(middleware.PlatformAuth(cfg, deps.PlatformSessions))
		{
			// Always reachable so a bootstrapped admin can resolve a temp password.
			psec.POST("/auth/logout", h.Platform.Logout)
			psec.POST("/auth/change-password", h.Platform.ChangePassword)

			pg := psec.Group("")
			pg.Use(middleware.RequirePasswordChanged())
			{
				registerConsole(pg, h)
				pg.POST("/venues", h.Platform.CreateVenue)
				pg.GET("/venues", h.Platform.ListVenues)
				pg.PATCH("/venues/:id/status", h.Platform.SetVenueStatus)

				// Subscription control plane: the feature catalog, the packages the
				// admin assembles from it, and each venue's subscription.
				if h.Plan != nil {
					pg.GET("/features", h.Plan.ListFeatures)
					pg.GET("/packages", h.Plan.ListPackages)
					pg.POST("/packages", h.Plan.CreatePackage)
					pg.GET("/packages/:id", h.Plan.GetPackage)
					pg.PUT("/packages/:id", h.Plan.UpdatePackage)
					pg.DELETE("/packages/:id", h.Plan.DeletePackage)
					pg.POST("/packages/:id/features", h.Plan.SetFeature)
					pg.POST("/packages/:id/features/move", h.Plan.MoveFeature)
				}
				if h.Subscription != nil {
					pg.GET("/subscriptions", h.Subscription.List)
					pg.GET("/venues/:id/subscription", h.Subscription.GetVenue)
					pg.PUT("/venues/:id/subscription", h.Subscription.Assign)
					pg.PATCH("/venues/:id/subscription/state", h.Subscription.SetState)
					pg.POST("/venues/:id/subscription/grant", h.Subscription.Grant)
					pg.POST("/venues/:id/subscription/revoke", h.Subscription.Revoke)
					pg.GET("/venues/:id/provisioning", h.Subscription.GetProvisioning)
					pg.POST("/venues/:id/provisioning/request", h.Subscription.RequestProvisioning)
					pg.PATCH("/venues/:id/provisioning", h.Subscription.SetProvisioning)
				}
			}
		}
	}

	// --- Venue auth (public) ---
	auth := v1.Group("/auth")
	{
		auth.POST("/login", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), openVenue(h), h.Auth.Login)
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
			auth.POST("/oauth/signin", middleware.RateLimit(deps.Redis, middleware.LoginLimiter), openVenue(h), h.OAuth.SignIn)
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
		secured.POST("/auth/change-password", middleware.RateLimit(deps.Redis, sensitiveLimiter), h.Auth.ChangePassword)
		// Someone who joined through Google or Apple has no temporary password to
		// change, so they need these two to get past the requirement.
		secured.GET("/account/profile", h.Account.Profile)
		secured.POST("/account/password-setup", middleware.RateLimit(deps.Redis, sensitiveLimiter), h.Account.SendPasswordSetup)

		// Everything else requires the temporary password to be changed first.
		gated := secured.Group("")
		gated.Use(middleware.RequirePasswordChanged())
		{
			// MFA enrollment & management for the signed-in user.
			if h.MFA != nil {
				gated.GET("/auth/mfa", h.MFA.Status)
				gated.POST("/auth/mfa/setup", h.MFA.Setup)
				gated.POST("/auth/mfa/confirm", h.MFA.Confirm)
				gated.DELETE("/auth/mfa", middleware.RateLimit(deps.Redis, sensitiveLimiter), h.MFA.Disable)
				gated.POST("/auth/mfa/recovery-codes", middleware.RateLimit(deps.Redis, sensitiveLimiter), h.MFA.RegenerateRecoveryCodes)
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

			registerVenueAudits(gated, h)
			gated.GET("/me/notifications", h.Notifications.Feed)
			gated.POST("/me/notifications/:id/read", h.Notifications.MarkRead)
			gated.POST("/me/notifications/read", h.Notifications.MarkManyRead)
			// Phones that receive the caller's push notifications.
			if h.Push != nil {
				gated.POST("/me/devices", h.Push.RegisterDevice)
				gated.DELETE("/me/devices", h.Push.RemoveDevice)
			}

			gated.GET("/account/sessions", h.Account.ListSessions)
			gated.DELETE("/account/sessions", h.Account.RevokeOtherSessions)
			gated.DELETE("/account/sessions/:id", h.Account.RevokeSession)
			gated.PATCH("/account/profile", h.Account.UpdateProfile)
			gated.POST("/account/email", middleware.RateLimit(deps.Redis, sensitiveLimiter), h.Account.ChangeEmail)
			gated.DELETE("/account/email", h.Account.CancelEmailChange)
			gated.DELETE("/account", middleware.RateLimit(deps.Redis, sensitiveLimiter), h.Account.DeleteAccount)

			// The venue's own rules. Everyone reads them; the owner decides.
			if h.VenueSettings != nil {
				gated.GET("/venue/settings", h.VenueSettings.Get)
				gated.PUT("/venue/settings/pay-timing", middleware.RequirePermission(domain.PermVenuePaymentTiming), h.VenueSettings.SetPayTiming)
			}

			// Owner-facing subscription: view the plan + entitlements, and toggle
			// features the plan entitles the venue to.
			if h.Subscription != nil {
				gated.GET("/subscription", middleware.RequirePermission(domain.PermVenueView), h.Subscription.MySubscription)
				gated.POST("/subscription/toggle", middleware.RequirePermission(domain.PermVenueManageModules), h.Subscription.ToggleFeature)
			}
			// Choosing and paying for a plan. Anyone who can open the page may
			// compare plans; only holders of subscription.manage may pay.
			if h.Billing != nil {
				pay := middleware.RequirePermission(domain.PermSubscriptionManage)
				gated.GET("/subscription/plans", middleware.RequirePermission(domain.PermVenueView), h.Billing.Plans)
				gated.GET("/subscription/quote", pay, h.Billing.Quote)
				gated.POST("/subscription/checkout", pay, middleware.RateLimit(deps.Redis, sensitiveLimiter), h.Billing.Checkout)
				gated.GET("/subscription/payments", pay, h.Billing.Payments)
				gated.POST("/subscription/payments/:id/confirm", pay, middleware.RateLimit(deps.Redis, sensitiveLimiter), h.Billing.Confirm)
				gated.PUT("/subscription/scheduled-change", pay, h.Billing.Schedule)
				gated.DELETE("/subscription/scheduled-change", pay, h.Billing.CancelScheduled)
			}

			gated.GET("/roles", middleware.RequirePermission(domain.PermRolesView), h.Role.List)
			gated.POST("/roles", middleware.RequirePermission(domain.PermRolesManage), h.Role.Create)

			gated.GET("/users", middleware.RequirePermission(domain.PermUsersView), h.Users.ListStaff)
			gated.GET("/users/:id", middleware.RequirePermission(domain.PermUsersView), h.Users.GetStaff)
			gated.PATCH("/users/:id", middleware.RequirePermission(domain.PermUsersManage), h.Users.UpdateStaff)
			gated.POST("/users/:id/restore", middleware.RequirePermission(domain.PermUsersManage), h.Users.Restore)
			gated.POST("/users/:id/logout", middleware.RequirePermission(domain.PermUsersManage), h.Users.ForceLogout)
			gated.POST("/users/:id/resend-invite", middleware.RequirePermission(domain.PermUsersManage),
				middleware.RateLimit(deps.Redis, inviteLimiter), h.Users.ResendInvite)
			gated.POST("/users", middleware.RequirePermission(domain.PermUsersManage), h.Users.CreateStaff)
			gated.PATCH("/users/:id/status", middleware.RequirePermission(domain.PermUsersManage), h.Users.SetStatus)
			gated.DELETE("/users/:id", middleware.RequirePermission(domain.PermUsersManage), h.Users.Remove)

			// Shifts: everyone reads their own; the roster is gated on the plan (402)
			// before the permission check. Edits are also refused while it is off.
			if h.Shifts != nil {
				gated.GET("/me/shifts", h.Shifts.Mine)

				view := middleware.RequirePermission(domain.PermShiftsView)
				manage := middleware.RequirePermission(domain.PermShiftsManage)
				sh := gated.Group("/shifts")
				sh.Use(middleware.RequireFeature(deps.Entitlements, domain.FeatureShifts))
				sh.GET("/roster", view, h.Shifts.Roster)
				sh.GET("/attendance", view, h.Shifts.Attendance)
				sh.GET("/people/:id", view, h.Shifts.Person)
				sh.PUT("/settings", manage, h.Shifts.SaveSettings)
				sh.POST("/templates", manage, h.Shifts.CreateTemplate)
				sh.PUT("/templates/:id", manage, h.Shifts.UpdateTemplate)
				sh.DELETE("/templates/:id", manage, h.Shifts.DeleteTemplate)
				sh.POST("/assignments", manage, h.Shifts.Assign)
				sh.DELETE("/assignments/:id", manage, h.Shifts.Unassign)
				sh.DELETE("/assignments/:id/exception", manage, h.Shifts.ClearException)
				sh.PUT("/exceptions", manage, h.Shifts.SetException)
				sh.POST("/copy-week", manage, h.Shifts.CopyWeek)
			}

			// Stations.
			if h.Stations != nil {
				gated.GET("/stations", middleware.RequirePermission(domain.PermStationsView), h.Stations.List)
				gated.POST("/stations", middleware.RequirePermission(domain.PermStationsManage), h.Stations.Create)
				gated.PUT("/stations/:id", middleware.RequirePermission(domain.PermStationsManage), h.Stations.Update)
				gated.DELETE("/stations/:id", middleware.RequirePermission(domain.PermStationsManage), h.Stations.Delete)
				gated.GET("/stations/staff-options", middleware.RequirePermission(domain.PermStationsManage), h.Stations.StaffOptions)
				gated.PUT("/stations/:id/staff", middleware.RequirePermission(domain.PermStationsManage), h.Stations.SetStaff)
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
				gated.PATCH("/menu/items/:id/availability", middleware.RequirePermission(domain.PermMenuManage), h.Menu.SetItemAvailability)
			}
			// Image uploads. This path has its own body limit (see middleware.applyBase).
			if h.Uploads != nil {
				gated.POST("/uploads/images", middleware.RequirePermission(domain.PermMenuManage),
					middleware.RateLimit(deps.Redis, uploadLimiter), h.Uploads.UploadImage)
			}
			// Starter data: suggested rows for a list that is still empty.
			if h.Starter != nil {
				for kind, perm := range domain.StarterPermissions {
					path := "/starter/" + string(kind)
					gated.GET(path, middleware.RequirePermission(perm), h.Starter.Suggest(kind))
					gated.POST(path, middleware.RequirePermission(perm), h.Starter.Fill(kind))
				}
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
				gated.POST("/orders/:id/release", middleware.RequirePermission(domain.PermOrdersCreate), h.Orders.Release)
				gated.GET("/tickets", middleware.RequirePermission(domain.PermOrdersView), h.Orders.ListTickets)
				gated.PATCH("/tickets/:id/status", middleware.RequirePermission(domain.PermOrdersUpdate), h.Orders.SetTicketStatus)
				gated.PATCH("/tickets/:id/serve-timing", middleware.RequirePermission(domain.PermOrdersUpdate), h.Orders.SetServeTiming)
				gated.PATCH("/tickets/:id/station", middleware.RequirePermission(domain.PermStationsManage), h.Orders.SetTicketStation)
				gated.GET("/me/board", middleware.RequirePermission(domain.PermStationsView), h.Orders.Board)
				gated.GET("/me/waiter-availability", middleware.RequirePermission(domain.PermOrdersUpdate), h.Orders.GetWaiterAvailability)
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
			// The whole surface is gated on the venue's plan including the loyalty
			// feature (402 if not) before the per-route permission check runs.
			if h.Loyalty != nil {
				view := middleware.RequirePermission(domain.PermLoyaltyView)
				cfg := middleware.RequirePermission(domain.PermLoyaltyConfigure)
				billing := middleware.RequirePermission(domain.PermInvoicesManage)

				loy := gated.Group("/loyalty")
				loy.Use(middleware.RequireFeature(deps.Entitlements, domain.FeatureLoyalty))

				loy.GET("/settings", view, h.Loyalty.GetSettings)
				loy.PUT("/settings", cfg, h.Loyalty.SaveSettings)

				loy.GET("/programs", view, h.Loyalty.ListPrograms)
				loy.POST("/programs", cfg, h.Loyalty.CreateProgram)
				loy.GET("/programs/:id", view, h.Loyalty.GetProgram)
				loy.PUT("/programs/:id", cfg, h.Loyalty.UpdateProgram)
				loy.PATCH("/programs/:id/active", cfg, h.Loyalty.SetProgramActive)
				loy.DELETE("/programs/:id", cfg, h.Loyalty.DeleteProgram)

				loy.GET("/promotions", view, h.Loyalty.ListPromotions)
				loy.POST("/promotions", cfg, h.Loyalty.CreatePromotion)
				loy.PUT("/promotions/:id", cfg, h.Loyalty.UpdatePromotion)
				loy.DELETE("/promotions/:id", cfg, h.Loyalty.DeletePromotion)
				// Applying a discount to a bill is a billing action.
				loy.POST("/promotions/apply", billing, h.Loyalty.ApplyPromotion)
				loy.POST("/invoices/:id/auto-discount", billing, h.Loyalty.AutoDiscount)

				loy.GET("/guests", view, h.Loyalty.ListGuests)
				loy.POST("/guests", cfg, h.Loyalty.CreateGuest)
				loy.GET("/guests/:id", view, h.Loyalty.GetGuest)
				loy.PUT("/guests/:id", cfg, h.Loyalty.UpdateGuest)
				loy.DELETE("/guests/:id", cfg, h.Loyalty.DeleteGuest)
				loy.GET("/guests/:id/rewards", view, h.Loyalty.GuestRewards)
				loy.POST("/guests/:id/redeem", cfg, h.Loyalty.Redeem)
			}
		}
	}
}
