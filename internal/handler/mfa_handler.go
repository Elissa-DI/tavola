package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// MFAHandler exposes TOTP multi-factor enrollment and management for the
// authenticated venue user.
type MFAHandler struct {
	mfa *service.MFAService
}

// NewMFAHandler constructs an MFAHandler.
func NewMFAHandler(mfa *service.MFAService) *MFAHandler {
	return &MFAHandler{mfa: mfa}
}

// Status reports whether MFA is enabled and how many recovery codes remain.
// @Summary  MFA status
// @Tags     mfa
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /auth/mfa [get]
func (h *MFAHandler) Status(c *gin.Context) {
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	res, err := h.mfa.Status(c.Request.Context(), vid, uid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

// Setup begins enrollment and returns the TOTP secret + otpauth URL.
// @Summary  Begin MFA enrollment
// @Tags     mfa
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /auth/mfa/setup [post]
func (h *MFAHandler) Setup(c *gin.Context) {
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	res, err := h.mfa.Setup(c.Request.Context(), vid, uid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

type mfaConfirmRequest struct {
	Code string `json:"code" validate:"required"`
}

// Confirm verifies the first code, activates MFA, and returns recovery codes.
// @Summary  Confirm MFA enrollment
// @Tags     mfa
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body mfaConfirmRequest true "first TOTP code"
// @Success  200 {object} response.Response
// @Router   /auth/mfa/confirm [post]
func (h *MFAHandler) Confirm(c *gin.Context) {
	var req mfaConfirmRequest
	if !bindJSON(c, &req) {
		return
	}
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	codes, err := h.mfa.Confirm(c.Request.Context(), vid, uid, req.Code)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"recovery_codes": codes})
}

type mfaPasswordRequest struct {
	Password string `json:"password" validate:"required"`
}

// Disable turns MFA off after re-authentication.
// @Summary  Disable MFA
// @Tags     mfa
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body mfaPasswordRequest true "current password"
// @Success  200 {object} response.Response
// @Router   /auth/mfa [delete]
func (h *MFAHandler) Disable(c *gin.Context) {
	var req mfaPasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	if err := h.mfa.Disable(c.Request.Context(), vid, uid, req.Password); err != nil {
		respondAccountError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "MFA disabled"})
}

// RegenerateRecoveryCodes issues a fresh set after re-authentication.
// @Summary  Regenerate MFA recovery codes
// @Tags     mfa
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body mfaPasswordRequest true "current password"
// @Success  200 {object} response.Response
// @Router   /auth/mfa/recovery-codes [post]
func (h *MFAHandler) RegenerateRecoveryCodes(c *gin.Context) {
	var req mfaPasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	codes, err := h.mfa.RegenerateRecoveryCodes(c.Request.Context(), vid, uid, req.Password)
	if err != nil {
		respondAccountError(c, err)
		return
	}
	response.OK(c, gin.H{"recovery_codes": codes})
}
