package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// OrderHandler exposes the orders engine: placing orders, station ticket boards,
// the ticket state machine, and waiter dispatch.
type OrderHandler struct {
	orders *service.OrderService
}

// NewOrderHandler constructs an OrderHandler.
func NewOrderHandler(o *service.OrderService) *OrderHandler {
	return &OrderHandler{orders: o}
}

type orderLineRequest struct {
	MenuItemID  string   `json:"menu_item_id" validate:"required,uuid"`
	VariantID   string   `json:"variant_id" validate:"omitempty,uuid"`
	Quantity    int      `json:"quantity" validate:"required,min=1"`
	Notes       string   `json:"notes" validate:"max=500"`
	ModifierIDs []string `json:"modifier_ids" validate:"omitempty,dive,uuid"`
}

type createOrderRequest struct {
	Type       string             `json:"type" validate:"required,oneof=dine_in takeaway remote"`
	TableID    string             `json:"table_id" validate:"omitempty,uuid"`
	GuestName  string             `json:"guest_name" validate:"max=160"`
	GuestPhone string             `json:"guest_phone" validate:"max=40"`
	Notes      string             `json:"notes" validate:"max=1000"`
	Lines      []orderLineRequest `json:"lines" validate:"required,min=1,dive"`
}

func (r createOrderRequest) toInput(createdBy uuid.UUID) service.CreateOrderInput {
	in := service.CreateOrderInput{
		Type: domain.OrderType(r.Type), GuestName: r.GuestName, GuestPhone: r.GuestPhone,
		Notes: r.Notes, CreatedBy: &createdBy,
	}
	if r.TableID != "" {
		if tid, err := uuid.Parse(r.TableID); err == nil {
			in.TableID = &tid
		}
	}
	for _, l := range r.Lines {
		line := service.OrderLineInput{Quantity: l.Quantity, Notes: l.Notes}
		line.MenuItemID, _ = uuid.Parse(l.MenuItemID)
		if l.VariantID != "" {
			if vid, err := uuid.Parse(l.VariantID); err == nil {
				line.VariantID = &vid
			}
		}
		for _, m := range l.ModifierIDs {
			if mid, err := uuid.Parse(m); err == nil {
				line.ModifierIDs = append(line.ModifierIDs, mid)
			}
		}
		in.Lines = append(in.Lines, line)
	}
	return in
}

// Create places an order.
// @Summary  Place an order
// @Tags     orders
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body createOrderRequest true "order"
// @Success  201 {object} response.Response
// @Router   /orders [post]
func (h *OrderHandler) Create(c *gin.Context) {
	var req createOrderRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	order, err := h.orders.Create(c.Request.Context(), vid, req.toInput(uid))
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, order)
}

// List returns orders, optionally filtered by status/type.
// @Summary  List orders
// @Tags     orders
// @Produce  json
// @Security BearerAuth
// @Param    status query string false "order status"
// @Param    type query string false "order type"
// @Success  200 {object} response.Response
// @Router   /orders [get]
func (h *OrderHandler) List(c *gin.Context) {
	vid, _ := venueID(c)
	f := repository.OrderFilter{
		Status: domain.OrderStatus(c.Query("status")),
		Type:   domain.OrderType(c.Query("type")),
	}
	out, err := h.orders.List(c.Request.Context(), vid, f)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"orders": out})
}

// Get returns one order with items and tickets.
// @Summary  Get an order
// @Tags     orders
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "order id"
// @Success  200 {object} response.Response
// @Router   /orders/{id} [get]
func (h *OrderHandler) Get(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	order, err := h.orders.Get(c.Request.Context(), vid, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, order)
}

type cancelOrderRequest struct {
	Reason string `json:"reason" validate:"max=500"`
}

// Cancel cancels an order that has not been served.
// @Summary  Cancel an order
// @Tags     orders
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "order id"
// @Param    body body cancelOrderRequest false "reason"
// @Success  200 {object} response.Response
// @Router   /orders/{id}/cancel [post]
func (h *OrderHandler) Cancel(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req cancelOrderRequest
	_ = c.ShouldBindJSON(&req) // body optional
	vid, _ := venueID(c)
	order, err := h.orders.Cancel(c.Request.Context(), vid, id, req.Reason)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, order)
}

// ListTickets returns tickets for station boards / dispatch.
// @Summary  List tickets
// @Tags     orders
// @Produce  json
// @Security BearerAuth
// @Param    status query string false "ticket status"
// @Param    station_id query string false "station id"
// @Success  200 {object} response.Response
// @Router   /tickets [get]
func (h *OrderHandler) ListTickets(c *gin.Context) {
	vid, _ := venueID(c)
	f := repository.TicketFilter{Status: domain.TicketStatus(c.Query("status"))}
	if sid := c.Query("station_id"); sid != "" {
		if id, err := uuid.Parse(sid); err == nil {
			f.StationID = &id
		}
	}
	out, err := h.orders.ListTickets(c.Request.Context(), vid, f)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"tickets": out})
}

type ticketStatusRequest struct {
	Status string `json:"status" validate:"required,oneof=preparing ready served cancelled"`
}

// SetTicketStatus advances a ticket through its state machine.
// @Summary  Advance a ticket
// @Tags     orders
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "ticket id"
// @Param    body body ticketStatusRequest true "status"
// @Success  200 {object} response.Response
// @Router   /tickets/{id}/status [patch]
func (h *OrderHandler) SetTicketStatus(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req ticketStatusRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	tk, err := h.orders.AdvanceTicket(c.Request.Context(), vid, id, domain.TicketStatus(req.Status))
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, tk)
}

type serveTimingRequest struct {
	Timing string `json:"timing" validate:"required,oneof=immediate with_order"`
}

// SetServeTiming sets whether a ticket serves immediately or waits for the rest
// of the order (the waiter's answer to "drinks now or with your food?").
// @Summary  Set ticket serve timing
// @Tags     orders
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "ticket id"
// @Param    body body serveTimingRequest true "timing"
// @Success  200 {object} response.Response
// @Router   /tickets/{id}/serve-timing [patch]
func (h *OrderHandler) SetServeTiming(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req serveTimingRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	tk, err := h.orders.SetTicketServeTiming(c.Request.Context(), vid, id, domain.ServeTiming(req.Timing))
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, tk)
}

// ListCalls returns the venue's waiter calls (active unless ?all=true).
// @Summary  List waiter calls
// @Tags     orders
// @Produce  json
// @Security BearerAuth
// @Param    all query bool false "include resolved"
// @Success  200 {object} response.Response
// @Router   /calls [get]
func (h *OrderHandler) ListCalls(c *gin.Context) {
	vid, _ := venueID(c)
	out, err := h.orders.ListCalls(c.Request.Context(), vid, c.Query("all") == "true")
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"calls": out})
}

// MyCalls returns the signed-in waiter's active calls.
// @Summary  My waiter calls
// @Tags     orders
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /me/calls [get]
func (h *OrderHandler) MyCalls(c *gin.Context) {
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	out, err := h.orders.MyCalls(c.Request.Context(), vid, uid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"calls": out})
}

// AcknowledgeCall marks a call as being handled.
// @Summary  Acknowledge a waiter call
// @Tags     orders
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "call id"
// @Success  200 {object} response.Response
// @Router   /calls/{id}/acknowledge [post]
func (h *OrderHandler) AcknowledgeCall(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	call, err := h.orders.AcknowledgeCall(c.Request.Context(), vid, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, call)
}

// ResolveCall closes a waiter call.
// @Summary  Resolve a waiter call
// @Tags     orders
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "call id"
// @Success  200 {object} response.Response
// @Router   /calls/{id}/resolve [post]
func (h *OrderHandler) ResolveCall(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	call, err := h.orders.ResolveCall(c.Request.Context(), vid, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, call)
}

type availabilityRequest struct {
	Available bool `json:"available"`
}

// SetWaiterAvailability toggles the signed-in user on/off shift for dispatch.
// @Summary  Set waiter availability
// @Tags     orders
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body availabilityRequest true "availability"
// @Success  200 {object} response.Response
// @Router   /me/waiter-availability [put]
func (h *OrderHandler) SetWaiterAvailability(c *gin.Context) {
	var req availabilityRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	if err := h.orders.SetWaiterAvailability(c.Request.Context(), vid, uid, req.Available); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"available": req.Available})
}

// GetWaiterAvailability reports whether the signed-in user is on shift.
// @Summary  My waiter availability
// @Tags     orders
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /me/waiter-availability [get]
func (h *OrderHandler) GetWaiterAvailability(c *gin.Context) {
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	available, err := h.orders.WaiterAvailability(c.Request.Context(), vid, uid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"available": available})
}

// MyTickets lists tickets assigned to the signed-in waiter awaiting delivery.
// @Summary  My assigned tickets
// @Tags     orders
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /me/tickets [get]
func (h *OrderHandler) MyTickets(c *gin.Context) {
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	out, err := h.orders.MyTickets(c.Request.Context(), vid, uid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"tickets": out})
}
