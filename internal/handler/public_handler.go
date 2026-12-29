package handler

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/middleware"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// PublicHandler exposes the anonymous guest surface: the live menu and table
// resolution reached by scanning a QR, calling a waiter, ordering and tracking.
// No authentication.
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
	if !bindOptionalJSON(c, &req) {
		return
	}
	res, err := h.public.CallWaiter(c.Request.Context(), c.Param("slug"), c.Param("code"), req.Note)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

// guestOrderLimiter slows floods from one table. guestTrackLimiter covers polling of
// one order's page. Neither counts per IP: a venue's guests share one address.
var (
	guestOrderLimiter = middleware.Limiter{Name: "guest-order", Limit: 6, Window: time.Minute,
		Key: middleware.TableLimiter.Key}
	guestTrackLimiter = middleware.Limiter{Name: "guest-track", Limit: 40, Window: time.Minute,
		Key: func(c *gin.Context) string { return c.Param("token") }}
)

type guestOrderLine struct {
	MenuItemID  string   `json:"menu_item_id" validate:"required,uuid"`
	VariantID   string   `json:"variant_id" validate:"omitempty,uuid"`
	Quantity    int      `json:"quantity" validate:"required,min=1,max=20"`
	Notes       string   `json:"notes" validate:"max=200"`
	ModifierIDs []string `json:"modifier_ids" validate:"max=30,dive,uuid"`
}

type guestOrderRequest struct {
	GuestName    string           `json:"guest_name" validate:"required,max=80"`
	GuestPhone   string           `json:"guest_phone" validate:"max=40"`
	Notes        string           `json:"notes" validate:"max=300"`
	DrinksTiming string           `json:"drinks_timing" validate:"omitempty,oneof=immediate with_order"`
	ClientKey    string           `json:"client_key" validate:"omitempty,uuid"`
	Lines        []guestOrderLine `json:"lines" validate:"required,min=1,max=30,dive"`
}

// PlaceOrder places an order from a scanned table.
// @Summary  Order from a table
// @Tags     public
// @Accept   json
// @Produce  json
// @Param    slug path string true "venue slug"
// @Param    code path string true "table public code"
// @Param    body body guestOrderRequest true "order"
// @Success  201 {object} response.Response
// @Router   /public/venues/{slug}/tables/{code}/orders [post]
func (h *PublicHandler) PlaceOrder(c *gin.Context) {
	var req guestOrderRequest
	if !bindJSON(c, &req) {
		return
	}
	lines := make([]orderLineRequest, 0, len(req.Lines))
	for _, l := range req.Lines {
		lines = append(lines, orderLineRequest(l))
	}
	res, err := h.public.PlaceOrder(c.Request.Context(), c.Param("slug"), c.Param("code"), service.GuestOrderInput{
		Name: req.GuestName, Phone: req.GuestPhone, Notes: req.Notes, ClientKey: req.ClientKey,
		DrinksTiming: domain.ServeTiming(req.DrinksTiming), Lines: orderLines(lines),
	})
	if err != nil {
		respondOrderError(c, err)
		return
	}
	response.Created(c, res)
}

// TrackOrder shows the progress of an order to whoever holds its token.
// @Summary  Track an order
// @Tags     public
// @Produce  json
// @Param    slug path string true "venue slug"
// @Param    token path string true "tracking token"
// @Success  200 {object} response.Response
// @Router   /public/venues/{slug}/orders/{token} [get]
func (h *PublicHandler) TrackOrder(c *gin.Context) {
	res, err := h.public.TrackOrder(c.Request.Context(), c.Param("slug"), c.Param("token"))
	if err != nil {
		respondOrderError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, res)
}
