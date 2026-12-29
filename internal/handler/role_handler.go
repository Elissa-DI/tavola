package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// RoleHandler exposes role management endpoints.
type RoleHandler struct {
	roles *service.RoleService
}

// NewRoleHandler constructs a RoleHandler.
func NewRoleHandler(roles *service.RoleService) *RoleHandler { return &RoleHandler{roles: roles} }

// List returns the venue's roles.
// @Summary  List roles
// @Tags     roles
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /roles [get]
func (h *RoleHandler) List(c *gin.Context) {
	vid, ok := venueID(c)
	if !ok {
		response.Unauthorized(c, "no venue context")
		return
	}
	roles, err := h.roles.List(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, roles)
}

type createRoleRequest struct {
	Name        string   `json:"name" validate:"required,min=2,max=60"`
	Description string   `json:"description" validate:"omitempty,max=200"`
	Permissions []string `json:"permissions" validate:"omitempty,dive,required"`
}

// Create adds a custom role. It answers 403 when a permission is not the caller's own.
// @Summary  Create a role
// @Tags     roles
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body createRoleRequest true "role"
// @Success  201 {object} response.Response
// @Router   /roles [post]
func (h *RoleHandler) Create(c *gin.Context) {
	vid, ok := venueID(c)
	if !ok {
		response.Unauthorized(c, "no venue context")
		return
	}
	var req createRoleRequest
	if !bindJSON(c, &req) {
		return
	}
	actor, _ := actorUserID(c)
	role, err := h.roles.Create(c.Request.Context(), vid, actor, service.CreateRoleInput{
		Name:        req.Name,
		Description: req.Description,
		Permissions: req.Permissions,
	})
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.Created(c, role)
}
