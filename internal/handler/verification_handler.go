package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// VerificationHandler exposes email-verification: requesting a confirmation link
// (authenticated) and consuming one (public, by token).
type VerificationHandler struct {
	verify *service.VerificationService
}

// NewVerificationHandler constructs a VerificationHandler.
func NewVerificationHandler(verify *service.VerificationService) *VerificationHandler {
	return &VerificationHandler{verify: verify}
}

// Send issues a verification link to the authenticated user's email.
// @Summary  Request an email-verification link
// @Tags     auth
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /auth/verify-email/send [post]
func (h *VerificationHandler) Send(c *gin.Context) {
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	if err := h.verify.Send(c.Request.Context(), vid, uid); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "if the email is unverified, a confirmation link has been sent"})
}

type verifyEmailRequest struct {
	Token string `json:"token" validate:"required"`
}

// Confirm consumes a verification token and marks the email verified.
// @Summary  Confirm an email address
// @Tags     auth
// @Accept   json
// @Produce  json
// @Param    body body verifyEmailRequest true "verification token"
// @Success  200 {object} response.Response
// @Router   /auth/verify-email [post]
func (h *VerificationHandler) Confirm(c *gin.Context) {
	var req verifyEmailRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.verify.Confirm(c.Request.Context(), req.Token); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "email verified"})
}
