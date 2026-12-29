package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// VenueSettingsHandler exposes the venue's own rules.
type VenueSettingsHandler struct {
	settings *service.VenueSettingsService
}

// NewVenueSettingsHandler constructs a VenueSettingsHandler.
func NewVenueSettingsHandler(settings *service.VenueSettingsService) *VenueSettingsHandler {
	return &VenueSettingsHandler{settings: settings}
}

// Get returns the venue's rules. Everyone who takes orders needs them.
// @Summary  Venue settings
// @Tags     venue
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /venue/settings [get]
func (h *VenueSettingsHandler) Get(c *gin.Context) {
	vid, _ := venueID(c)
	view, err := h.settings.Get(c.Request.Context(), vid)
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, view)
}

type payTimingRequest struct {
	// PayTiming is first, after or any.
	PayTiming string `json:"pay_timing" validate:"required,oneof=first after any"`
}

// SetPayTiming changes when guests pay.
// @Summary  Decide when guests pay
// @Tags     venue
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body payTimingRequest true "rule"
// @Success  200 {object} response.Response
// @Router   /venue/settings/pay-timing [put]
func (h *VenueSettingsHandler) SetPayTiming(c *gin.Context) {
	var req payTimingRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	view, err := h.settings.SetPayTiming(c.Request.Context(), vid, domain.PayTiming(req.PayTiming))
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, view)
}
