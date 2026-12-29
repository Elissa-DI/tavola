package handler

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/middleware"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// PlatformConsoleHandler exposes the platform console: users, admins, roles,
// settings, venue types and venue management.
type PlatformConsoleHandler struct {
	PlatformConsoleDeps
}

// PlatformConsoleDeps are the services behind the console.
type PlatformConsoleDeps struct {
	Users    *service.PlatformUserService
	Admins   *service.PlatformAdminService
	Roles    *service.RoleTemplateService
	Types    *service.VenueTypeService
	Settings *service.SettingsService
	Venues   *service.VenueService
	Features *service.FeatureUsageService
}

// NewPlatformConsoleHandler constructs a PlatformConsoleHandler.
func NewPlatformConsoleHandler(d PlatformConsoleDeps) *PlatformConsoleHandler {
	return &PlatformConsoleHandler{d}
}

// reply answers with the value or the error.
func reply[T any](c *gin.Context, v T, err error) {
	if err != nil {
		respondPlatformError(c, err)
		return
	}
	response.OK(c, v)
}

// done answers an action that returns nothing.
func done(c *gin.Context, err error) { reply(c, gin.H{"done": true}, err) }

// --- Venue users ---

// ListUsers returns a page of users across every venue.
// @Summary  List venue users
// @Tags     platform-users
// @Produce  json
// @Security BearerAuth
// @Param    q query string false "name, email or venue"
// @Param    venue query []string false "venue ids"
// @Param    status query []string false "active, invited, disabled, locked, deleted"
// @Param    role query []string false "role names"
// @Param    mfa query string false "on or off"
// @Param    page query int false "page"
// @Param    per_page query int false "page size, up to 100"
// @Success  200 {object} response.Response
// @Router   /platform/users [get]
func (h *PlatformConsoleHandler) ListUsers(c *gin.Context) {
	q := &queryReader{c: c}
	page, size := q.page()
	f := domain.PlatformUserFilter{
		Query: q.text("q"), VenueIDs: q.ids("venue"), Statuses: q.list("status"), Roles: q.list("role"),
		SessionFrom: q.time("session_from"), SessionTo: q.time("session_to"),
		CreatedFrom: q.time("created_from"), CreatedTo: q.time("created_to"),
		Sort: c.Query("sort"), Desc: q.desc(), Limit: size, Offset: (page - 1) * size,
	}
	switch c.Query("mfa") {
	case "":
	case "on", "off":
		on := c.Query("mfa") == "on"
		f.MFA = &on
	default:
		q.fail("mfa")
	}
	if !q.ok() {
		return
	}
	users, total, err := h.Users.List(c.Request.Context(), f)
	if err != nil {
		respondPlatformError(c, err)
		return
	}
	paginate(c, users, page, size, total)
}

// UserSummary returns the figures of the users page and the role names.
// @Summary  Venue user figures
// @Tags     platform-users
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/users/summary [get]
func (h *PlatformConsoleHandler) UserSummary(c *gin.Context) {
	s, err := h.Users.Summary(c.Request.Context())
	reply(c, s, err)
}

// GetUser returns one user.
// @Summary  Get a venue user
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id} [get]
func (h *PlatformConsoleHandler) GetUser(c *gin.Context) {
	if id, ok := pathID(c, "id"); ok {
		u, err := h.Users.Get(c.Request.Context(), id)
		reply(c, u, err)
	}
}

// userAction runs an action on the user in the path and records the venue it
// belongs to in the audit trail.
func (h *PlatformConsoleHandler) userAction(c *gin.Context, act func(context.Context, uuid.UUID) (*domain.PlatformUser, error)) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	u, err := act(c.Request.Context(), id)
	if u != nil {
		middleware.SetAuditVenue(c, u.VenueID)
	} else if known, gerr := h.Users.Get(c.Request.Context(), id); gerr == nil {
		middleware.SetAuditVenue(c, known.VenueID) // a refusal belongs to the venue too
	}
	reply(c, u, err)
}

type updateUserNameRequest struct {
	FirstName string `json:"first_name" validate:"required,max=80"`
	LastName  string `json:"last_name" validate:"omitempty,max=80"`
}

// UpdateUser changes a user's name.
// @Summary  Rename a venue user
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Param    body body updateUserNameRequest true "name"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id} [patch]
func (h *PlatformConsoleHandler) UpdateUser(c *gin.Context) {
	var req updateUserNameRequest
	if !bindJSON(c, &req) {
		return
	}
	h.userAction(c, func(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
		return h.Users.UpdateName(ctx, id, req.FirstName, req.LastName)
	})
}

type suspendRequest struct {
	Suspended *bool `json:"suspended" validate:"required"`
}

// SetUserStatus suspends or reactivates a user.
// @Summary  Suspend or reactivate a venue user
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Param    body body suspendRequest true "state"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id}/status [patch]
func (h *PlatformConsoleHandler) SetUserStatus(c *gin.Context) {
	var req suspendRequest
	if !bindJSON(c, &req) {
		return
	}
	if *req.Suspended {
		h.userAction(c, h.Users.Suspend)
		return
	}
	h.userAction(c, h.Users.Reactivate)
}

type lockUserRequest struct {
	Minutes int `json:"minutes" validate:"required,min=1,max=525600"`
}

// LockUser blocks sign-in for a while.
// @Summary  Lock a venue user
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Param    body body lockUserRequest true "duration"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id}/lock [post]
func (h *PlatformConsoleHandler) LockUser(c *gin.Context) {
	var req lockUserRequest
	if !bindJSON(c, &req) {
		return
	}
	h.userAction(c, func(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
		return h.Users.Lock(ctx, id, time.Duration(req.Minutes)*time.Minute)
	})
}

// UnlockUser lifts a lock.
// @Summary  Unlock a venue user
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id}/unlock [post]
func (h *PlatformConsoleHandler) UnlockUser(c *gin.Context) { h.userAction(c, h.Users.Unlock) }

// LogoutUser ends every session of a user.
// @Summary  Force a venue user to sign out
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id}/logout [post]
func (h *PlatformConsoleHandler) LogoutUser(c *gin.Context) { h.userAction(c, h.Users.ForceLogout) }

// SendUserPasswordLink emails a set-password link.
// @Summary  Email a venue user a password link
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id}/password-link [post]
func (h *PlatformConsoleHandler) SendUserPasswordLink(c *gin.Context) {
	h.userAction(c, h.Users.SendPasswordLink)
}

// ResetUserMFA turns off a user's second step.
// @Summary  Reset a venue user's two-step sign-in
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id}/reset-mfa [post]
func (h *PlatformConsoleHandler) ResetUserMFA(c *gin.Context) { h.userAction(c, h.Users.ResetMFA) }

// DeleteUser soft-deletes a user.
// @Summary  Delete a venue user
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id} [delete]
func (h *PlatformConsoleHandler) DeleteUser(c *gin.Context) { h.userAction(c, h.Users.Delete) }

// RestoreUser brings a deleted user back.
// @Summary  Restore a venue user
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id}/restore [post]
func (h *PlatformConsoleHandler) RestoreUser(c *gin.Context) { h.userAction(c, h.Users.Restore) }

// UserSessions lists a user's recent sessions.
// @Summary  List a venue user's sessions
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id}/sessions [get]
func (h *PlatformConsoleHandler) UserSessions(c *gin.Context) {
	if id, ok := pathID(c, "id"); ok {
		s, err := h.Users.Sessions(c.Request.Context(), id)
		reply(c, s, err)
	}
}

// RevokeUserSession ends one session of a user.
// @Summary  End a venue user's session
// @Tags     platform-users
// @Security BearerAuth
// @Param    id path string true "user id"
// @Param    sid path string true "session id"
// @Success  200 {object} response.Response
// @Router   /platform/users/{id}/sessions/{sid} [delete]
func (h *PlatformConsoleHandler) RevokeUserSession(c *gin.Context) {
	sid, ok := pathID(c, "sid")
	if !ok {
		return
	}
	h.userAction(c, func(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
		middleware.SetAuditTarget(c, id.String())
		if err := h.Users.RevokeSession(ctx, id, sid); err != nil {
			return nil, err
		}
		return h.Users.Get(ctx, id)
	})
}

// --- Platform admins ---

// ListAdmins returns every platform admin.
// @Summary  List platform admins
// @Tags     platform-admins
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/admins [get]
func (h *PlatformConsoleHandler) ListAdmins(c *gin.Context) {
	list, err := h.Admins.List(c.Request.Context())
	reply(c, list, err)
}

type inviteAdminRequest struct {
	Name  string `json:"name" validate:"required,min=2,max=120"`
	Email string `json:"email" validate:"required,email,max=254"`
}

// InviteAdmin creates an admin and emails them a set-password link.
// @Summary  Invite a platform admin
// @Tags     platform-admins
// @Security BearerAuth
// @Param    body body inviteAdminRequest true "admin"
// @Success  201 {object} response.Response
// @Router   /platform/admins [post]
func (h *PlatformConsoleHandler) InviteAdmin(c *gin.Context) {
	var req inviteAdminRequest
	if !bindJSON(c, &req) {
		return
	}
	admin, err := h.Admins.Invite(c.Request.Context(), req.Name, req.Email)
	if err != nil {
		respondPlatformError(c, err)
		return
	}
	middleware.SetAuditTarget(c, admin.ID.String())
	response.Created(c, admin)
}

// adminAction runs an action of the signed-in admin on another one.
func adminAction(c *gin.Context, act func(ctx context.Context, actor, id uuid.UUID) error) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	actor, _ := platformAdminID(c)
	done(c, act(c.Request.Context(), actor, id))
}

// SetAdminStatus suspends or reactivates another admin.
// @Summary  Suspend or reactivate a platform admin
// @Tags     platform-admins
// @Security BearerAuth
// @Param    id path string true "admin id"
// @Param    body body suspendRequest true "state"
// @Success  200 {object} response.Response
// @Router   /platform/admins/{id}/status [patch]
func (h *PlatformConsoleHandler) SetAdminStatus(c *gin.Context) {
	var req suspendRequest
	if !bindJSON(c, &req) {
		return
	}
	adminAction(c, func(ctx context.Context, actor, id uuid.UUID) error {
		return h.Admins.SetSuspended(ctx, actor, id, *req.Suspended)
	})
}

// LogoutAdmin ends another admin's sessions.
// @Summary  Force a platform admin to sign out
// @Tags     platform-admins
// @Security BearerAuth
// @Param    id path string true "admin id"
// @Success  200 {object} response.Response
// @Router   /platform/admins/{id}/logout [post]
func (h *PlatformConsoleHandler) LogoutAdmin(c *gin.Context) { adminAction(c, h.Admins.ForceLogout) }

// UnlockAdmin lifts another admin's failed sign-in lock.
// @Summary  Unlock a platform admin
// @Tags     platform-admins
// @Security BearerAuth
// @Param    id path string true "admin id"
// @Success  200 {object} response.Response
// @Router   /platform/admins/{id}/unlock [post]
func (h *PlatformConsoleHandler) UnlockAdmin(c *gin.Context) { adminAction(c, h.Admins.Unlock) }

// SendAdminPasswordLink emails another admin a set-password link.
// @Summary  Email a platform admin a password link
// @Tags     platform-admins
// @Security BearerAuth
// @Param    id path string true "admin id"
// @Success  200 {object} response.Response
// @Router   /platform/admins/{id}/password-link [post]
func (h *PlatformConsoleHandler) SendAdminPasswordLink(c *gin.Context) {
	adminAction(c, h.Admins.SendPasswordLink)
}

// DeleteAdmin soft-deletes another admin.
// @Summary  Delete a platform admin
// @Tags     platform-admins
// @Security BearerAuth
// @Param    id path string true "admin id"
// @Success  200 {object} response.Response
// @Router   /platform/admins/{id} [delete]
func (h *PlatformConsoleHandler) DeleteAdmin(c *gin.Context) { adminAction(c, h.Admins.Delete) }

type setPasswordRequest struct {
	Token       string `json:"token" validate:"required,max=200"`
	NewPassword string `json:"new_password" validate:"required,min=8,max=200"`
}

// SetPassword consumes an admin's set-password link.
// @Summary  Set a platform password from a link
// @Tags     platform
// @Param    body body setPasswordRequest true "token and password"
// @Success  200 {object} response.Response
// @Router   /platform/auth/set-password [post]
func (h *PlatformConsoleHandler) SetPassword(c *gin.Context) {
	var req setPasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	done(c, h.Admins.SetPassword(c.Request.Context(), req.Token, req.NewPassword))
}

// Me returns the signed-in admin.
// @Summary  Own platform profile
// @Tags     platform
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/auth/me [get]
func (h *PlatformConsoleHandler) Me(c *gin.Context) {
	id, _ := platformAdminID(c)
	admin, err := h.Admins.Me(c.Request.Context(), id)
	reply(c, admin, err)
}

type updateMeRequest struct {
	Name string `json:"name" validate:"required,min=2,max=120"`
}

// UpdateMe changes the signed-in admin's name.
// @Summary  Update own platform profile
// @Tags     platform
// @Security BearerAuth
// @Param    body body updateMeRequest true "profile"
// @Success  200 {object} response.Response
// @Router   /platform/auth/me [patch]
func (h *PlatformConsoleHandler) UpdateMe(c *gin.Context) {
	var req updateMeRequest
	if !bindJSON(c, &req) {
		return
	}
	id, _ := platformAdminID(c)
	admin, err := h.Admins.UpdateMe(c.Request.Context(), id, req.Name)
	reply(c, admin, err)
}

// MySessions lists the signed-in admin's sessions.
// @Summary  Own platform sessions
// @Tags     platform
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/auth/sessions [get]
func (h *PlatformConsoleHandler) MySessions(c *gin.Context) {
	id, _ := platformAdminID(c)
	current, _ := sessionID(c)
	list, err := h.Admins.MySessions(c.Request.Context(), id, current)
	reply(c, list, err)
}

// RevokeMySession ends one of the admin's own sessions.
// @Summary  End own platform session
// @Tags     platform
// @Security BearerAuth
// @Param    id path string true "session id"
// @Success  200 {object} response.Response
// @Router   /platform/auth/sessions/{id} [delete]
func (h *PlatformConsoleHandler) RevokeMySession(c *gin.Context) {
	adminAction(c, h.Admins.RevokeMySession)
}

// RevokeMyOtherSessions signs the admin out everywhere else.
// @Summary  End other platform sessions
// @Tags     platform
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/auth/sessions [delete]
func (h *PlatformConsoleHandler) RevokeMyOtherSessions(c *gin.Context) {
	id, _ := platformAdminID(c)
	current, _ := sessionID(c)
	done(c, h.Admins.RevokeMyOtherSessions(c.Request.Context(), id, current))
}

// --- Roles and permissions ---

// ListPermissions returns the permission catalog.
// @Summary  Permission catalog
// @Tags     platform-roles
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/permissions [get]
func (h *PlatformConsoleHandler) ListPermissions(c *gin.Context) {
	list, err := h.Roles.Permissions(c.Request.Context())
	reply(c, list, err)
}

// ListRoleTemplates returns the default roles.
// @Summary  List role templates
// @Tags     platform-roles
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/role-templates [get]
func (h *PlatformConsoleHandler) ListRoleTemplates(c *gin.Context) {
	list, err := h.Roles.List(c.Request.Context())
	reply(c, list, err)
}

type updateRoleRequest struct {
	Description string   `json:"description" validate:"omitempty,max=200"`
	Permissions []string `json:"permissions" validate:"max=200,dive,required"`
}

// UpdateRoleTemplate edits a default role.
// @Summary  Update a role template
// @Tags     platform-roles
// @Security BearerAuth
// @Param    id path string true "template id"
// @Param    body body updateRoleRequest true "role"
// @Success  200 {object} response.Response
// @Router   /platform/role-templates/{id} [put]
func (h *PlatformConsoleHandler) UpdateRoleTemplate(c *gin.Context) {
	id, ok := pathID(c, "id")
	var req updateRoleRequest
	if !ok || !bindJSON(c, &req) {
		return
	}
	t, err := h.Roles.Update(c.Request.Context(), id, req.Description, req.Permissions)
	reply(c, t, err)
}

// ApplyRoleTemplate copies a default role's permissions to existing venues.
// @Summary  Apply a role template to existing venues
// @Tags     platform-roles
// @Security BearerAuth
// @Param    id path string true "template id"
// @Success  200 {object} response.Response
// @Router   /platform/role-templates/{id}/apply [post]
func (h *PlatformConsoleHandler) ApplyRoleTemplate(c *gin.Context) {
	if id, ok := pathID(c, "id"); ok {
		res, err := h.Roles.Apply(c.Request.Context(), id)
		reply(c, res, err)
	}
}

// ListVenueRoles returns a venue's roles.
// @Summary  List a venue's roles
// @Tags     platform-roles
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/roles [get]
func (h *PlatformConsoleHandler) ListVenueRoles(c *gin.Context) {
	if id, ok := pathID(c, "id"); ok {
		list, err := h.Roles.VenueRoles(c.Request.Context(), id)
		reply(c, list, err)
	}
}

// UpdateVenueRole edits a role of a venue.
// @Summary  Update a venue's role
// @Tags     platform-roles
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Param    roleId path string true "role id"
// @Param    body body updateRoleRequest true "role"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/roles/{roleId} [put]
func (h *PlatformConsoleHandler) UpdateVenueRole(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	roleID, ok := pathID(c, "roleId")
	var req updateRoleRequest
	if !ok || !bindJSON(c, &req) {
		return
	}
	done(c, h.Roles.UpdateVenueRole(c.Request.Context(), id, roleID, req.Description, req.Permissions))
}

// --- Settings ---

// GetSettings returns the platform settings and their defaults.
// @Summary  Platform settings
// @Tags     platform-settings
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/settings [get]
func (h *PlatformConsoleHandler) GetSettings(c *gin.Context) {
	s, err := h.Settings.Get(c.Request.Context())
	reply(c, s, err)
}

// updateSettingsRequest: blank or 0 returns a setting to its default.
type updateSettingsRequest struct {
	BrandName          string `json:"brand_name" validate:"omitempty,max=60"`
	BrandTagLine       string `json:"brand_tagline" validate:"omitempty,max=120"`
	BrandWebsite       string `json:"brand_website" validate:"omitempty,max=200"`
	SupportEmail       string `json:"support_email" validate:"omitempty,email,max=254"`
	LockoutThreshold   int    `json:"lockout_threshold" validate:"omitempty,min=3,max=20"`
	LockoutMinutes     int    `json:"lockout_minutes" validate:"omitempty,min=1,max=1440"`
	MaintenanceMessage string `json:"maintenance_message" validate:"omitempty,max=300"`
}

// UpdateSettings replaces the platform settings.
// @Summary  Update platform settings
// @Tags     platform-settings
// @Security BearerAuth
// @Param    body body updateSettingsRequest true "settings"
// @Success  200 {object} response.Response
// @Router   /platform/settings [put]
func (h *PlatformConsoleHandler) UpdateSettings(c *gin.Context) {
	var req updateSettingsRequest
	if !bindJSON(c, &req) {
		return
	}
	actor, _ := platformAdminID(c)
	s, err := h.Settings.Update(c.Request.Context(), actor, service.SettingsInput{
		BrandName: req.BrandName, BrandTagLine: req.BrandTagLine, BrandWebsite: req.BrandWebsite,
		SupportEmail: req.SupportEmail, MaintenanceMessage: req.MaintenanceMessage,
		LockoutThreshold: req.LockoutThreshold, LockoutMinutes: req.LockoutMinutes,
	})
	reply(c, s, err)
}

// Notice returns the banner text shown to signed-in venue users.
// @Summary  Platform notice
// @Tags     me
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /me/notice [get]
func (h *PlatformConsoleHandler) Notice(c *gin.Context) {
	response.OK(c, gin.H{"maintenance_message": h.Settings.Current().MaintenanceMessage})
}

// --- Venue types ---

type venueTypeRequest struct {
	Name      string `json:"name" validate:"required,min=2,max=40"`
	Icon      string `json:"icon" validate:"required,max=40"`
	Active    *bool  `json:"active" validate:"required"`
	SortOrder int    `json:"sort_order" validate:"min=0,max=10000"`
}

func (r venueTypeRequest) input() service.VenueTypeInput {
	return service.VenueTypeInput{Name: r.Name, Icon: r.Icon, Active: *r.Active, SortOrder: r.SortOrder}
}

// ListVenueTypes returns every venue type.
// @Summary  List venue types
// @Tags     platform-venue-types
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/venue-types [get]
func (h *PlatformConsoleHandler) ListVenueTypes(c *gin.Context) {
	list, err := h.Types.List(c.Request.Context())
	reply(c, list, err)
}

// CreateVenueType adds a venue type.
// @Summary  Create a venue type
// @Tags     platform-venue-types
// @Security BearerAuth
// @Param    body body venueTypeRequest true "type"
// @Success  201 {object} response.Response
// @Router   /platform/venue-types [post]
func (h *PlatformConsoleHandler) CreateVenueType(c *gin.Context) {
	var req venueTypeRequest
	if !bindJSON(c, &req) {
		return
	}
	t, err := h.Types.Create(c.Request.Context(), req.input())
	if err != nil {
		respondPlatformError(c, err)
		return
	}
	middleware.SetAuditTarget(c, string(t.Key))
	response.Created(c, t)
}

// UpdateVenueType edits a venue type.
// @Summary  Update a venue type
// @Tags     platform-venue-types
// @Security BearerAuth
// @Param    key path string true "type key"
// @Param    body body venueTypeRequest true "type"
// @Success  200 {object} response.Response
// @Router   /platform/venue-types/{key} [put]
func (h *PlatformConsoleHandler) UpdateVenueType(c *gin.Context) {
	var req venueTypeRequest
	if !bindJSON(c, &req) {
		return
	}
	t, err := h.Types.Update(c.Request.Context(), domain.VenueType(c.Param("key")), req.input())
	reply(c, t, err)
}

// DeleteVenueType removes an unused venue type.
// @Summary  Delete a venue type
// @Tags     platform-venue-types
// @Security BearerAuth
// @Param    key path string true "type key"
// @Success  200 {object} response.Response
// @Router   /platform/venue-types/{key} [delete]
func (h *PlatformConsoleHandler) DeleteVenueType(c *gin.Context) {
	done(c, h.Types.Delete(c.Request.Context(), domain.VenueType(c.Param("key"))))
}

// --- Venues ---

// GetVenue returns one venue.
// @Summary  Get a venue
// @Tags     platform
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id} [get]
func (h *PlatformConsoleHandler) GetVenue(c *gin.Context) {
	if id, ok := pathID(c, "id"); ok {
		v, err := h.Venues.Get(c.Request.Context(), id)
		reply(c, v, err)
	}
}

// ListDeletedVenues returns the soft-deleted venues.
// @Summary  List deleted venues
// @Tags     platform
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/venues/deleted [get]
func (h *PlatformConsoleHandler) ListDeletedVenues(c *gin.Context) {
	list, err := h.Venues.ListDeleted(c.Request.Context())
	reply(c, list, err)
}

type updateVenueRequest struct {
	Name string `json:"name" validate:"required,min=2,max=120"`
	Type string `json:"venue_type" validate:"required,max=40"`
}

// UpdateVenue edits a venue's details.
// @Summary  Update a venue
// @Tags     platform
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Param    body body updateVenueRequest true "venue"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id} [put]
func (h *PlatformConsoleHandler) UpdateVenue(c *gin.Context) {
	id, ok := pathID(c, "id")
	var req updateVenueRequest
	if !ok || !bindJSON(c, &req) {
		return
	}
	v, err := h.Venues.Update(c.Request.Context(), id, req.Name, domain.VenueType(req.Type))
	reply(c, v, err)
}

type deleteVenueRequest struct {
	ConfirmName string `json:"confirm_name" validate:"required,max=120"`
	Password    string `json:"password" validate:"required,max=200"`
}

// DeleteVenue soft-deletes a venue; the admin confirms with their password.
// @Summary  Delete a venue
// @Tags     platform
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Param    body body deleteVenueRequest true "confirmation"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id} [delete]
func (h *PlatformConsoleHandler) DeleteVenue(c *gin.Context) {
	id, ok := pathID(c, "id")
	var req deleteVenueRequest
	if !ok || !bindJSON(c, &req) {
		return
	}
	actor, _ := platformAdminID(c)
	v, err := h.Venues.Delete(c.Request.Context(), actor, id, req.ConfirmName, req.Password)
	reply(c, v, err)
}

// RestoreVenue brings a deleted venue back.
// @Summary  Restore a venue
// @Tags     platform
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/restore [post]
func (h *PlatformConsoleHandler) RestoreVenue(c *gin.Context) {
	if id, ok := pathID(c, "id"); ok {
		v, err := h.Venues.Restore(c.Request.Context(), id)
		reply(c, v, err)
	}
}

// FeatureUsage counts the venues each feature reaches.
// @Summary  Feature usage
// @Tags     platform
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/features/usage [get]
func (h *PlatformConsoleHandler) FeatureUsage(c *gin.Context) {
	list, err := h.Features.Usage(c.Request.Context())
	reply(c, list, err)
}
