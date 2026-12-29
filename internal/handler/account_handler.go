package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// AccountHandler exposes a user's self-service account and session management.
type AccountHandler struct {
	account *service.AccountService
}

// NewAccountHandler constructs an AccountHandler.
func NewAccountHandler(account *service.AccountService) *AccountHandler {
	return &AccountHandler{account: account}
}

// ListSessions returns the user's sessions.
// @Summary  List my sessions
// @Tags     account
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /account/sessions [get]
func (h *AccountHandler) ListSessions(c *gin.Context) {
	uid, _ := actorUserID(c)
	sid, _ := sessionID(c)
	sessions, err := h.account.ListSessions(c.Request.Context(), uid, sid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, sessions)
}

// RevokeSession revokes one of the user's sessions.
// @Summary  Revoke a session
// @Tags     account
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "session id"
// @Success  200 {object} response.Response
// @Router   /account/sessions/{id} [delete]
func (h *AccountHandler) RevokeSession(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.BadRequest(c, "invalid session id", nil)
		return
	}
	uid, _ := actorUserID(c)
	if err := h.account.RevokeSession(c.Request.Context(), uid, id); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "session revoked"})
}

// RevokeOtherSessions logs the user out everywhere except the current session.
// @Summary  Revoke all other sessions
// @Tags     account
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /account/sessions [delete]
func (h *AccountHandler) RevokeOtherSessions(c *gin.Context) {
	uid, _ := actorUserID(c)
	sid, _ := sessionID(c)
	if err := h.account.RevokeOtherSessions(c.Request.Context(), uid, sid); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "all other sessions revoked"})
}

type deleteAccountRequest struct {
	Password string `json:"password" validate:"required,max=200"`
	Code     string `json:"code" validate:"max=40"` // required when MFA is on
}

// DeleteAccount soft-deletes the authenticated account after re-authentication.
// @Summary  Delete my account
// @Tags     account
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body deleteAccountRequest true "password and MFA code"
// @Success  200 {object} response.Response
// @Router   /account [delete]
func (h *AccountHandler) DeleteAccount(c *gin.Context) {
	var req deleteAccountRequest
	if !bindJSON(c, &req) {
		return
	}
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	if err := h.account.DeleteAccount(c.Request.Context(), vid, uid, req.Password, req.Code); err != nil {
		respondAccountError(c, err)
		return
	}
	// A soft delete only. Full erasure is specified in
	// docs/PERFECTIONISM_LEVEL_1.md and is not yet implemented.
	response.OK(c, gin.H{"message": "account deleted and sessions revoked; full data erasure is pending"})
}

// Profile returns the signed-in user's own account.
// @Summary  Get my profile
// @Tags     account
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /account/profile [get]
func (h *AccountHandler) Profile(c *gin.Context) {
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	p, err := h.account.Profile(c.Request.Context(), vid, uid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, p)
}

type updateProfileRequest struct {
	FirstName string `json:"first_name" validate:"required,max=80"`
	LastName  string `json:"last_name" validate:"max=80"`
}

// UpdateProfile changes the signed-in user's name.
// @Summary  Update my name
// @Tags     account
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body updateProfileRequest true "name"
// @Success  200 {object} response.Response
// @Router   /account/profile [patch]
func (h *AccountHandler) UpdateProfile(c *gin.Context) {
	var req updateProfileRequest
	if !bindJSON(c, &req) {
		return
	}
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	p, err := h.account.UpdateName(c.Request.Context(), vid, uid, req.FirstName, req.LastName)
	if err != nil {
		respondAccountError(c, err)
		return
	}
	response.OK(c, p)
}

type changeEmailRequest struct {
	NewEmail string `json:"new_email" validate:"required,email,max=200"`
	Password string `json:"password" validate:"required,max=200"`
}

// ChangeEmail asks to move the account to a new address.
// @Summary  Request a change of email address
// @Tags     account
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body changeEmailRequest true "new address and current password"
// @Success  200 {object} response.Response
// @Router   /account/email [post]
func (h *AccountHandler) ChangeEmail(c *gin.Context) {
	var req changeEmailRequest
	if !bindJSON(c, &req) {
		return
	}
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	if err := h.account.RequestEmailChange(c.Request.Context(), vid, uid, req.NewEmail, req.Password); err != nil {
		respondAccountError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "a confirmation link was sent to the new address"})
}

// CancelEmailChange drops a requested change of address.
// @Summary  Cancel a change of email address
// @Tags     account
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /account/email [delete]
func (h *AccountHandler) CancelEmailChange(c *gin.Context) {
	uid, _ := actorUserID(c)
	if err := h.account.CancelEmailChange(c.Request.Context(), uid); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "email change cancelled"})
}

// SendPasswordSetup emails a set-password link to a user who has no password.
// @Summary  Email me a link to set a password
// @Tags     account
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /account/password-setup [post]
func (h *AccountHandler) SendPasswordSetup(c *gin.Context) {
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	if err := h.account.SendPasswordSetup(c.Request.Context(), vid, uid); err != nil {
		respondAccountError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "a link to set your password was sent to your email address"})
}
