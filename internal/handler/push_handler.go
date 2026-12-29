package handler

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/middleware"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// PushHandler registers the phones that receive push notifications.
type PushHandler struct {
	push *service.PushService
}

// NewPushHandler constructs a PushHandler.
func NewPushHandler(p *service.PushService) *PushHandler { return &PushHandler{push: p} }

// guestDeviceLimiter counts per order, like the tracking page.
var guestDeviceLimiter = middleware.Limiter{Name: "guest-device", Limit: 10, Window: time.Minute,
	Key: func(c *gin.Context) string { return c.Param("token") }}

type deviceRequest struct {
	Token    string `json:"token" validate:"required,max=100"`
	Platform string `json:"platform" validate:"required,oneof=ios android"`
}

type removeDeviceRequest struct {
	Token string `json:"token" validate:"required,max=100"`
}

// RegisterDevice sends the caller's notifications to this phone until the session ends.
// @Summary  Receive push notifications on this phone
// @Tags     notifications
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body deviceRequest true "Expo push token and platform (ios or android)"
// @Success  200 {object} response.Response
// @Failure  422 {object} response.Response
// @Router   /me/devices [post]
func (h *PushHandler) RegisterDevice(c *gin.Context) {
	vid, ok1 := venueID(c)
	uid, ok2 := actorUserID(c)
	sid, ok3 := sessionID(c)
	if !ok1 || !ok2 || !ok3 {
		response.Unauthorized(c, "no user context")
		return
	}
	var req deviceRequest
	if !bindJSON(c, &req) {
		return
	}
	err := h.push.RegisterStaff(c.Request.Context(), domain.StaffPushDevice{
		PushDevice: domain.PushDevice{Token: req.Token, Platform: req.Platform},
		UserID:     uid, VenueID: vid, SessionID: sid,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"registered": true})
}

// RemoveDevice stops push notifications on one of the caller's phones.
// @Summary  Stop push notifications on this phone
// @Tags     notifications
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body removeDeviceRequest true "Expo push token"
// @Success  200 {object} response.Response
// @Router   /me/devices [delete]
func (h *PushHandler) RemoveDevice(c *gin.Context) {
	uid, ok := actorUserID(c)
	if !ok {
		response.Unauthorized(c, "no user context")
		return
	}
	var req removeDeviceRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.push.RemoveStaff(c.Request.Context(), uid, req.Token); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"registered": false})
}

// RegisterGuestDevice sends the news of one order to a guest's phone.
// @Summary  Follow an order with push notifications
// @Tags     public
// @Accept   json
// @Produce  json
// @Param    slug path string true "venue slug"
// @Param    token path string true "tracking token"
// @Param    body body deviceRequest true "Expo push token and platform (ios or android)"
// @Success  200 {object} response.Response
// @Failure  404 {object} response.Response
// @Failure  422 {object} response.Response
// @Router   /public/venues/{slug}/orders/{token}/devices [post]
func (h *PushHandler) RegisterGuestDevice(c *gin.Context) {
	var req deviceRequest
	if !bindJSON(c, &req) {
		return
	}
	err := h.push.RegisterGuest(c.Request.Context(), c.Param("slug"), c.Param("token"),
		domain.PushDevice{Token: req.Token, Platform: req.Platform})
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"registered": true})
}
