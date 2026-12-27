package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
	"github.com/Elissa-DI/tavola/pkg/validator"
)

// PublicHandler exposes the anonymous guest surface: the live menu and table
// resolution reached by scanning a QR. No authentication, read-only.
type PublicHandler struct {
	public *service.PublicMenuService
}

// NewPublicHandler constructs a PublicHandler.
func NewPublicHandler(p *service.PublicMenuService) *PublicHandler {
	return &PublicHandler{public: p}
}

// Menu returns a venue's live menu by slug.
// @Summary  Public live menu
// @Tags     public
// @Produce  json
// @Param    slug path string true "venue slug"
// @Success  200 {object} response.Response
// @Router   /public/venues/{slug}/menu [get]
func (h *PublicHandler) Menu(c *gin.Context) {
	menu, err := h.public.LiveMenu(c.Request.Context(), c.Param("slug"))
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, menu)
}

// ResolveTable maps a scanned QR (venue slug + table code) to a table/room.
// @Summary  Resolve a scanned table/room
// @Tags     public
// @Produce  json
// @Param    slug path string true "venue slug"
// @Param    code path string true "table public code"
// @Success  200 {object} response.Response
// @Router   /public/venues/{slug}/tables/{code} [get]
func (h *PublicHandler) ResolveTable(c *gin.Context) {
	t, err := h.public.ResolveTable(c.Request.Context(), c.Param("slug"), c.Param("code"))
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, t)
}

type callWaiterRequest struct {
	Note string `json:"note" validate:"max=280"`
}

// CallWaiter raises a staff alert from a scanned table (e.g. "we're ready to
// order" or "the bill, please"). Unauthenticated and rate-limited.
// @Summary  Call a waiter
// @Tags     public
// @Accept   json
// @Produce  json
// @Param    slug path string true "venue slug"
// @Param    code path string true "table public code"
// @Param    body body callWaiterRequest false "optional note"
// @Success  200 {object} response.Response
// @Router   /public/venues/{slug}/tables/{code}/call-waiter [post]
func (h *PublicHandler) CallWaiter(c *gin.Context) {
	var req callWaiterRequest
	_ = c.ShouldBindJSON(&req) // body optional
	if errs := validator.Validate(&req); errs != nil {
		response.UnprocessableEntity(c, "validation failed", errs)
		return
	}
	res, err := h.public.CallWaiter(c.Request.Context(), c.Param("slug"), c.Param("code"), req.Note)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}
