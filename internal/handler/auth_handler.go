package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// AuthHandler exposes authentication and onboarding endpoints.
type AuthHandler struct {
	auth *service.AuthService
}

// NewAuthHandler constructs an AuthHandler.
func NewAuthHandler(auth *service.AuthService) *AuthHandler { return &AuthHandler{auth: auth} }

type registerRequest struct {
	VenueName string `json:"venue_name" validate:"required,min=2,max=120"`
	VenueType string `json:"venue_type" validate:"omitempty,oneof=restaurant bar cafe hybrid"`
	Email     string `json:"email" validate:"required,email"`
	Password  string `json:"password" validate:"required,min=8,max=200"`
	FirstName string `json:"first_name" validate:"omitempty,max=80"`
	LastName  string `json:"last_name" validate:"omitempty,max=80"`
}

// Register onboards a new venue and its owner.
// @Summary  Register a new venue and owner
// @Tags     auth
// @Accept   json
// @Produce  json
// @Param    body body registerRequest true "registration"
// @Success  201 {object} response.Response
// @Router   /auth/register [post]
func (h *AuthHandler) Register(c *gin.Context) {
	var req registerRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.auth.Register(c.Request.Context(), service.RegisterInput{
		VenueName: req.VenueName,
		VenueType: domain.VenueType(req.VenueType),
		Email:     req.Email,
		Password:  req.Password,
		FirstName: req.FirstName,
		LastName:  req.LastName,
		UserAgent: c.Request.UserAgent(),
		IP:        c.ClientIP(),
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, res)
}

type loginRequest struct {
	VenueSlug string `json:"venue_slug" validate:"required"`
	Email     string `json:"email" validate:"required,email"`
	Password  string `json:"password" validate:"required"`
}

// Login authenticates a user within a venue.
// @Summary  Log in
// @Tags     auth
// @Accept   json
// @Produce  json
// @Param    body body loginRequest true "credentials"
// @Success  200 {object} response.Response
// @Router   /auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.auth.Login(c.Request.Context(), req.VenueSlug, req.Email, req.Password,
		c.Request.UserAgent(), c.ClientIP())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token" validate:"required"`
}

// Refresh rotates the session and issues new tokens.
// @Summary  Refresh tokens
// @Tags     auth
// @Accept   json
// @Produce  json
// @Param    body body refreshRequest true "refresh token"
// @Success  200 {object} response.Response
// @Router   /auth/refresh [post]
func (h *AuthHandler) Refresh(c *gin.Context) {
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

// Logout revokes the current session.
// @Summary  Log out
// @Tags     auth
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /auth/logout [post]
func (h *AuthHandler) Logout(c *gin.Context) {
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

// Me returns the authenticated principal.
// @Summary  Current user
// @Tags     auth
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /auth/me [get]
func (h *AuthHandler) Me(c *gin.Context) {
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	roles, _ := c.Get("user_roles")
	perms, _ := c.Get("user_perms")
	permList := make([]string, 0)
	if set, ok := perms.(map[string]struct{}); ok {
		for p := range set {
			permList = append(permList, p)
		}
	}
	response.OK(c, gin.H{
		"user_id":     uid,
		"venue_id":    vid,
		"roles":       roles,
		"permissions": permList,
	})
}
