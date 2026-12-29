package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/middleware"
)

// registerConsole adds the platform console. Every route in pg already requires
// a platform admin whose password is not temporary.
func registerConsole(pg *gin.RouterGroup, h *Handlers) {
	con := h.Console

	pg.GET("/auth/me", con.Me)
	pg.PATCH("/auth/me", con.UpdateMe)
	pg.GET("/auth/sessions", con.MySessions)
	pg.DELETE("/auth/sessions", con.RevokeMyOtherSessions)
	pg.DELETE("/auth/sessions/:id", con.RevokeMySession)

	pg.GET("/users", con.ListUsers)
	pg.GET("/users/summary", con.UserSummary)
	pg.GET("/users/:id", con.GetUser)
	pg.PATCH("/users/:id", con.UpdateUser)
	pg.DELETE("/users/:id", con.DeleteUser)
	pg.PATCH("/users/:id/status", con.SetUserStatus)
	pg.POST("/users/:id/lock", con.LockUser)
	pg.POST("/users/:id/unlock", con.UnlockUser)
	pg.POST("/users/:id/logout", con.LogoutUser)
	pg.POST("/users/:id/password-link", con.SendUserPasswordLink)
	pg.POST("/users/:id/reset-mfa", con.ResetUserMFA)
	pg.POST("/users/:id/restore", con.RestoreUser)
	pg.GET("/users/:id/sessions", con.UserSessions)
	pg.DELETE("/users/:id/sessions/:sid", con.RevokeUserSession)

	pg.GET("/admins", con.ListAdmins)
	pg.POST("/admins", con.InviteAdmin)
	pg.DELETE("/admins/:id", con.DeleteAdmin)
	pg.PATCH("/admins/:id/status", con.SetAdminStatus)
	pg.POST("/admins/:id/logout", con.LogoutAdmin)
	pg.POST("/admins/:id/unlock", con.UnlockAdmin)
	pg.POST("/admins/:id/password-link", con.SendAdminPasswordLink)

	pg.GET("/permissions", con.ListPermissions)
	pg.GET("/role-templates", con.ListRoleTemplates)
	pg.PUT("/role-templates/:id", con.UpdateRoleTemplate)
	pg.POST("/role-templates/:id/apply", con.ApplyRoleTemplate)
	pg.GET("/venues/:id/roles", con.ListVenueRoles)
	pg.PUT("/venues/:id/roles/:roleId", con.UpdateVenueRole)

	pg.GET("/settings", con.GetSettings)
	pg.PUT("/settings", con.UpdateSettings)

	pg.GET("/venue-types", con.ListVenueTypes)
	pg.POST("/venue-types", con.CreateVenueType)
	pg.PUT("/venue-types/:key", con.UpdateVenueType)
	pg.DELETE("/venue-types/:key", con.DeleteVenueType)

	pg.GET("/venues/deleted", con.ListDeletedVenues)
	pg.GET("/venues/:id", con.GetVenue)
	pg.PUT("/venues/:id", con.UpdateVenue)
	pg.DELETE("/venues/:id", con.DeleteVenue)
	pg.POST("/venues/:id/restore", con.RestoreVenue)
	pg.GET("/features/usage", con.FeatureUsage)

	pg.GET("/audits", h.Audits.List(platformScope))
	pg.GET("/audits/stats", h.Audits.Stats(platformScope))
	pg.GET("/audits/actions", h.Audits.Actions(platformScope))
	pg.GET("/audits/export.csv", h.Audits.Export(platformScope))
}

// registerVenueAudits adds the venue's own audit trail and the platform notice.
func registerVenueAudits(gated *gin.RouterGroup, h *Handlers) {
	view := middleware.RequirePermission(domain.PermAuditView)
	gated.GET("/audits", view, h.Audits.List(venueScope))
	gated.GET("/audits/stats", view, h.Audits.Stats(venueScope))
	gated.GET("/audits/actions", view, h.Audits.Actions(venueScope))
	gated.GET("/audits/export.csv", view, h.Audits.Export(venueScope))
	gated.GET("/me/notice", h.Console.Notice)
}

// openVenue explains to the staff of a suspended venue why sign-in is refused.
func openVenue(h *Handlers) gin.HandlerFunc {
	return middleware.RequireOpenVenue(h.Console.Venues.StatusBySlug, func() string {
		return h.Console.Settings.Current().SupportEmail
	})
}
