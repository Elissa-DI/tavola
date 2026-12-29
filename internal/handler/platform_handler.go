package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/middleware"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// PlatformHandler exposes platform super-admin auth and venue provisioning.
type PlatformHandler struct {
	auth   *service.PlatformAuthService
	venues *service.VenueService
}

// NewPlatformHandler constructs a PlatformHandler.
func NewPlatformHandler(auth *service.PlatformAuthService, venues *service.VenueService) *PlatformHandler {
	return &PlatformHandler{auth: auth, venues: venues}
}

type platformLoginRequest struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required"`
}

// PlatformLogin authenticates a platform admin.
// @Summary  Platform admin login
// @Tags     platform
// @Accept   json
// @Produce  json
// @Param    body body platformLoginRequest true "credentials"
// @Success  200 {object} response.Response
// @Router   /platform/auth/login [post]
func (h *PlatformHandler) Login(c *gin.Context) {
	var req platformLoginRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.auth.Login(c.Request.Context(), req.Email, req.Password,
		c.Request.UserAgent(), c.ClientIP())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

// PlatformRefresh rotates a platform session.
// @Summary  Platform admin token refresh
// @Tags     platform
// @Accept   json
// @Produce  json
// @Param    body body refreshRequest true "refresh token"
// @Success  200 {object} response.Response
// @Router   /platform/auth/refresh [post]
func (h *PlatformHandler) Refresh(c *gin.Context) {
	var req refreshRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.auth.Refresh(c.Request.Context(), req.RefreshToken,
		c.Request.UserAgent(), c.ClientIP())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

// PlatformLogout revokes the current platform session.
// @Summary  Platform admin logout
// @Tags     platform
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/auth/logout [post]
func (h *PlatformHandler) Logout(c *gin.Context) {
	sid, ok := sessionID(c)
	if !ok {
		response.Unauthorized(c, "no active session")
		return
	}
	if err := h.auth.Logout(c.Request.Context(), sid); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"logged_out": true})
}

// PlatformChangePassword changes the admin's password.
// @Summary  Platform admin change password
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body changePasswordRequest true "passwords"
// @Success  200 {object} response.Response
// @Router   /platform/auth/change-password [post]
func (h *PlatformHandler) ChangePassword(c *gin.Context) {
	var req changePasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	aid, _ := platformAdminID(c)
	if err := h.auth.ChangePassword(c.Request.Context(), aid, req.CurrentPassword, req.NewPassword); err != nil {
		respondPlatformError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "password changed; sign in again"})
}

type createVenueRequest struct {
	VenueName  string `json:"venue_name" validate:"required,min=2,max=120"`
	VenueType  string `json:"venue_type" validate:"required,max=40"`
	OwnerEmail string `json:"owner_email" validate:"required,email"`
	FirstName  string `json:"first_name" validate:"omitempty,max=80"`
	LastName   string `json:"last_name" validate:"omitempty,max=80"`
}

// CreateVenue provisions a venue and emails its owner a set-password link.
// @Summary  Create a venue and its owner
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body createVenueRequest true "venue"
// @Success  201 {object} response.Response
// @Router   /platform/venues [post]
func (h *PlatformHandler) CreateVenue(c *gin.Context) {
	var req createVenueRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.venues.Create(c.Request.Context(), service.CreateVenueInput{
		VenueName:  req.VenueName,
		VenueType:  domain.VenueType(req.VenueType),
		OwnerEmail: req.OwnerEmail,
		FirstName:  req.FirstName,
		LastName:   req.LastName,
	})
	if err != nil {
		respondPlatformError(c, err)
		return
	}
	middleware.SetAuditTarget(c, res.Venue.ID.String())
	middleware.SetAuditVenue(c, res.Venue.ID)
	response.Created(c, res)
}

// ListVenues lists all venues.
// @Summary  List venues
// @Tags     platform
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/venues [get]
func (h *PlatformHandler) ListVenues(c *gin.Context) {
	venues, err := h.venues.List(c.Request.Context())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, venues)
}

type setVenueStatusRequest struct {
	Status string `json:"status" validate:"required,oneof=active suspended closed"`
}

// SetVenueStatus activates, suspends or closes a venue.
// @Summary  Set venue status
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Param    body body setVenueStatusRequest true "status"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/status [patch]
func (h *PlatformHandler) SetVenueStatus(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.BadRequest(c, "invalid venue id", nil)
		return
	}
	var req setVenueStatusRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.venues.SetStatus(c.Request.Context(), id, domain.VenueStatus(req.Status)); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "status updated"})
}
