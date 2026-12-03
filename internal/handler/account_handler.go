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

// DeleteAccount soft-deletes the authenticated account.
// @Summary  Delete my account
// @Tags     account
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /account [delete]
func (h *AccountHandler) DeleteAccount(c *gin.Context) {
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	if err := h.account.DeleteAccount(c.Request.Context(), vid, uid); err != nil {
		respondError(c, err)
		return
	}
	// NOTE: minimal soft-delete only. Full erasure is specified in
	// docs/PERFECTIONISM_LEVEL_1.md and is not yet implemented.
	response.OK(c, gin.H{"message": "account deactivated and sessions revoked; full data erasure is pending"})
}
