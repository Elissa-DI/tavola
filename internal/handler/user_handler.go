package handler

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/middleware"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// inviteLimiter keeps "send the invitation again" from flooding a mailbox. It
// counts per invited person.
var inviteLimiter = middleware.Limiter{
	Name: "invite", Limit: 3, Window: middleware.LoginLimiter.Window,
	Key: func(c *gin.Context) string { return c.GetString(middleware.VenueIDKey) + ":" + c.Param("id") },
}

// UserHandler exposes staff management within a venue.
type UserHandler struct {
	users *service.UserService
}

// NewUserHandler constructs a UserHandler.
func NewUserHandler(users *service.UserService) *UserHandler { return &UserHandler{users: users} }

type createStaffRequest struct {
	Email     string      `json:"email" validate:"required,email,max=200"`
	FirstName string      `json:"first_name" validate:"omitempty,max=80"`
	LastName  string      `json:"last_name" validate:"omitempty,max=80"`
	RoleIDs   []uuid.UUID `json:"role_ids" validate:"omitempty,max=20"`
}

// CreateStaff creates a staff account and emails its set-password link.
// @Summary  Create a staff user
// @Tags     users
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body createStaffRequest true "staff"
// @Success  201 {object} response.Response
// @Router   /users [post]
func (h *UserHandler) CreateStaff(c *gin.Context) {
	var req createStaffRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	actor, _ := actorUserID(c)
	res, err := h.users.CreateStaff(c.Request.Context(), service.CreateStaffInput{
		VenueID:   vid,
		InvitedBy: actor,
		Email:     req.Email,
		FirstName: req.FirstName,
		LastName:  req.LastName,
		RoleIDs:   req.RoleIDs,
	})
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.Created(c, res)
}

// holds reports whether the signed-in user has a permission.
func holds(c *gin.Context, code string) bool {
	perms, _ := c.Get(middleware.UserPermsKey)
	set, _ := perms.(map[string]struct{})
	_, ok := set[code]
	return ok
}

// ListStaff lists the venue's staff with their roles and shift state.
// @Summary  List staff users
// @Tags     users
// @Produce  json
// @Security BearerAuth
// @Param    removed query bool false "include removed accounts"
// @Success  200 {object} response.Response
// @Router   /users [get]
func (h *UserHandler) ListStaff(c *gin.Context) {
	vid, _ := venueID(c)
	users, err := h.users.List(c.Request.Context(), vid, c.Query("removed") == "true" && holds(c, domain.PermUsersManage))
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, users)
}

// GetStaff returns one person. Their devices are shown to people who manage
// staff, and their recent changes to people who may read the audit trail.
// @Summary  Get a staff user
// @Tags     users
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /users/{id} [get]
func (h *UserHandler) GetStaff(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	d, err := h.users.Get(c.Request.Context(), vid, id, holds(c, domain.PermUsersManage), holds(c, domain.PermAuditView))
	if err != nil {
		respondStaffError(c, err)
		return
	}
	if d.IsDeleted() && !holds(c, domain.PermUsersManage) {
		response.NotFound(c, "not found")
		return
	}
	response.OK(c, d)
}

type updateStaffRequest struct {
	FirstName *string      `json:"first_name" validate:"omitempty,max=80"`
	LastName  *string      `json:"last_name" validate:"omitempty,max=80"`
	RoleIDs   *[]uuid.UUID `json:"role_ids" validate:"omitempty,max=20"`
}

// UpdateStaff changes a person's name and roles.
// @Summary  Update a staff user
// @Tags     users
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "user id"
// @Param    body body updateStaffRequest true "changes"
// @Success  200 {object} response.Response
// @Router   /users/{id} [patch]
func (h *UserHandler) UpdateStaff(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req updateStaffRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	actor, _ := actorUserID(c)
	p, err := h.users.Update(c.Request.Context(), service.UpdateStaffInput{
		VenueID: vid, ActorID: actor, UserID: id,
		FirstName: req.FirstName, LastName: req.LastName, RoleIDs: req.RoleIDs,
	})
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, p)
}

type setUserStatusRequest struct {
	Status string `json:"status" validate:"required,oneof=active disabled"`
}

// SetStatus enables or disables a staff account.
// @Summary  Set staff status
// @Tags     users
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "user id"
// @Param    body body setUserStatusRequest true "status"
// @Success  200 {object} response.Response
// @Router   /users/{id}/status [patch]
func (h *UserHandler) SetStatus(c *gin.Context) {
	var req setUserStatusRequest
	if !bindJSON(c, &req) {
		return
	}
	h.act(c, "status updated", func(ctx context.Context, venue, actor, user uuid.UUID) error {
		return h.users.SetStatus(ctx, venue, actor, user, domain.UserStatus(req.Status))
	})
}

// Remove soft-deletes a staff account.
// @Summary  Remove a staff user
// @Tags     users
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /users/{id} [delete]
func (h *UserHandler) Remove(c *gin.Context) { h.act(c, "user removed", h.users.Remove) }

// Restore brings a removed staff account back.
// @Summary  Restore a staff user
// @Tags     users
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /users/{id}/restore [post]
func (h *UserHandler) Restore(c *gin.Context) {
	h.act(c, "user restored", func(ctx context.Context, venue, actor, user uuid.UUID) error {
		_, err := h.users.Restore(ctx, venue, actor, user)
		return err
	})
}

// ForceLogout signs a person out of every device.
// @Summary  Sign a staff user out everywhere
// @Tags     users
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /users/{id}/logout [post]
func (h *UserHandler) ForceLogout(c *gin.Context) { h.act(c, "signed out", h.users.ForceLogout) }

// ResendInvite emails a new set-password link to someone who never signed in.
// @Summary  Send a staff invitation again
// @Tags     users
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /users/{id}/resend-invite [post]
func (h *UserHandler) ResendInvite(c *gin.Context) { h.act(c, "invitation sent", h.users.ResendInvite) }

// act runs one staff action that needs nothing but who, on whom, and where.
func (h *UserHandler) act(c *gin.Context, done string, do func(ctx context.Context, venueID, actorID, userID uuid.UUID) error) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	actor, _ := actorUserID(c)
	if err := do(c.Request.Context(), vid, actor, id); err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, gin.H{"message": done})
}
