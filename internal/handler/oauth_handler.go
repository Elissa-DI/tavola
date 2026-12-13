package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// OAuthHandler exposes third-party ("Sign in with Google/Apple") authentication
// and identity link management. The client obtains a provider ID token and posts
// it here; the backend verifies it and maps it to an existing venue user.
type OAuthHandler struct {
	oauth *service.OAuthService
}

// NewOAuthHandler constructs an OAuthHandler.
func NewOAuthHandler(oauth *service.OAuthService) *OAuthHandler {
	return &OAuthHandler{oauth: oauth}
}

type oauthSignInRequest struct {
	VenueSlug string `json:"venue_slug" validate:"required"`
	Provider  string `json:"provider" validate:"required,oneof=google apple"`
	IDToken   string `json:"id_token" validate:"required"`
}

// SignIn verifies a provider ID token and issues Tavola tokens.
// @Summary  Sign in with a third-party provider
// @Tags     auth
// @Accept   json
// @Produce  json
// @Param    body body oauthSignInRequest true "provider id token"
// @Success  200 {object} response.Response
// @Router   /auth/oauth/signin [post]
func (h *OAuthHandler) SignIn(c *gin.Context) {
	var req oauthSignInRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.oauth.SignIn(c.Request.Context(), req.VenueSlug, req.Provider, req.IDToken,
		c.Request.UserAgent(), c.ClientIP())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

// ListIdentities returns the authenticated user's linked providers.
// @Summary  List linked identities
// @Tags     auth
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /auth/oauth/identities [get]
func (h *OAuthHandler) ListIdentities(c *gin.Context) {
	uid, _ := actorUserID(c)
	ids, err := h.oauth.List(c.Request.Context(), uid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"identities": ids})
}

type oauthLinkRequest struct {
	Provider string `json:"provider" validate:"required,oneof=google apple"`
	IDToken  string `json:"id_token" validate:"required"`
}

// LinkIdentity attaches a provider identity to the authenticated user.
// @Summary  Link a third-party identity
// @Tags     auth
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body oauthLinkRequest true "provider id token"
// @Success  200 {object} response.Response
// @Router   /auth/oauth/identities [post]
func (h *OAuthHandler) LinkIdentity(c *gin.Context) {
	var req oauthLinkRequest
	if !bindJSON(c, &req) {
		return
	}
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	if err := h.oauth.Link(c.Request.Context(), vid, uid, req.Provider, req.IDToken); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "identity linked"})
}

// UnlinkIdentity removes a provider identity from the authenticated user.
// @Summary  Unlink a third-party identity
// @Tags     auth
// @Produce  json
// @Security BearerAuth
// @Param    provider path string true "provider" Enums(google, apple)
// @Success  200 {object} response.Response
// @Router   /auth/oauth/identities/{provider} [delete]
func (h *OAuthHandler) UnlinkIdentity(c *gin.Context) {
	uid, _ := actorUserID(c)
	provider := c.Param("provider")
	if err := h.oauth.Unlink(c.Request.Context(), uid, provider); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "identity unlinked"})
}
