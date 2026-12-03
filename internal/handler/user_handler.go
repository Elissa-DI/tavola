package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// UserHandler exposes staff management within a venue.
type UserHandler struct {
	users *service.UserService
}

// NewUserHandler constructs a UserHandler.
func NewUserHandler(users *service.UserService) *UserHandler { return &UserHandler{users: users} }

type createStaffRequest struct {
	Email     string   `json:"email" validate:"required,email"`
	FirstName string   `json:"first_name" validate:"omitempty,max=80"`
	LastName  string   `json:"last_name" validate:"omitempty,max=80"`
	RoleIDs   []string `json:"role_ids" validate:"omitempty,dive,uuid"`
}

// CreateStaff creates a staff account with a temporary password.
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
	roleIDs := make([]uuid.UUID, 0, len(req.RoleIDs))
	for _, s := range req.RoleIDs {
		id, err := uuid.Parse(s)
		if err != nil {
			response.BadRequest(c, "invalid role id", nil)
			return
		}
		roleIDs = append(roleIDs, id)
	}
	res, err := h.users.CreateStaff(c.Request.Context(), service.CreateStaffInput{
		VenueID:   vid,
		InvitedBy: actor,
		Email:     req.Email,
		FirstName: req.FirstName,
		LastName:  req.LastName,
		RoleIDs:   roleIDs,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, res)
}

// ListStaff lists the venue's staff.
// @Summary  List staff users
// @Tags     users
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /users [get]
func (h *UserHandler) ListStaff(c *gin.Context) {
	vid, _ := venueID(c)
	users, err := h.users.List(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, users)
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
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.BadRequest(c, "invalid user id", nil)
		return
	}
	var req setUserStatusRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	if err := h.users.SetStatus(c.Request.Context(), vid, id, domain.UserStatus(req.Status)); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "status updated"})
}

// Remove soft-deletes a staff account.
// @Summary  Remove a staff user
// @Tags     users
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /users/{id} [delete]
func (h *UserHandler) Remove(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.BadRequest(c, "invalid user id", nil)
		return
	}
	vid, _ := venueID(c)
	if err := h.users.Remove(c.Request.Context(), vid, id); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "user removed"})
}
