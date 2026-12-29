package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// NotificationHandler exposes the authenticated user's in-app notification feed.
type NotificationHandler struct {
	notifications *service.NotificationService
}

// NewNotificationHandler constructs a NotificationHandler.
func NewNotificationHandler(n *service.NotificationService) *NotificationHandler {
	return &NotificationHandler{notifications: n}
}

// Feed lists the current user's in-app notifications.
// @Summary  In-app notification feed
// @Tags     notifications
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /me/notifications [get]
func (h *NotificationHandler) Feed(c *gin.Context) {
	vid, ok1 := venueID(c)
	uid, ok2 := actorUserID(c)
	if !ok1 || !ok2 {
		response.Unauthorized(c, "no user context")
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	items, err := h.notifications.Feed(c.Request.Context(), vid, uid, limit)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, items)
}

// MarkRead marks one in-app notification as read.
// @Summary  Mark notification read
// @Tags     notifications
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "notification id"
// @Success  200 {object} response.Response
// @Router   /me/notifications/{id}/read [post]
func (h *NotificationHandler) MarkRead(c *gin.Context) {
	vid, ok1 := venueID(c)
	uid, ok2 := actorUserID(c)
	if !ok1 || !ok2 {
		response.Unauthorized(c, "no user context")
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.BadRequest(c, "invalid notification id", nil)
		return
	}
	if err := h.notifications.MarkRead(c.Request.Context(), vid, uid, id); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"read": true})
}

type markReadRequest struct {
	IDs []string `json:"ids" validate:"required,min=1,max=100,dive,uuid"`
}

// MarkManyRead marks notifications as read once the user has seen them.
// @Summary  Mark notifications read
// @Tags     notifications
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body markReadRequest true "1 to 100 notification ids; unknown and already read ones are ignored"
// @Success  200 {object} response.Response
// @Router   /me/notifications/read [post]
func (h *NotificationHandler) MarkManyRead(c *gin.Context) {
	vid, ok1 := venueID(c)
	uid, ok2 := actorUserID(c)
	if !ok1 || !ok2 {
		response.Unauthorized(c, "no user context")
		return
	}
	var req markReadRequest
	if !bindJSON(c, &req) {
		return
	}
	ids := make([]uuid.UUID, 0, len(req.IDs))
	for _, raw := range req.IDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			response.BadRequest(c, "invalid notification id", nil)
			return
		}
		ids = append(ids, id)
	}
	read, err := h.notifications.MarkManyRead(c.Request.Context(), vid, uid, ids)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"read": read})
}
