package handler

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// TableHandler exposes admin CRUD and state control for bookable spaces
// (tables and rooms).
type TableHandler struct {
	tables *service.TableService
}

// NewTableHandler constructs a TableHandler.
func NewTableHandler(t *service.TableService) *TableHandler {
	return &TableHandler{tables: t}
}

type tableRequest struct {
	Label  string `json:"label" validate:"required,max=120"`
	Kind   string `json:"kind" validate:"omitempty,oneof=table room"`
	Zone   string `json:"zone" validate:"max=120"`
	Seats  int    `json:"seats" validate:"min=0,max=1000"`
	Active *bool  `json:"active"`
}

func (r tableRequest) toInput() service.TableInput {
	return service.TableInput{Label: r.Label, Kind: domain.TableKind(r.Kind), Zone: r.Zone, Seats: r.Seats, Active: r.Active}
}

// List returns the venue's tables/rooms.
// @Summary  List tables and rooms
// @Tags     tables
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /tables [get]
func (h *TableHandler) List(c *gin.Context) {
	vid, _ := venueID(c)
	out, err := h.tables.List(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"tables": out})
}

// Create adds a table/room.
// @Summary  Create a table or room
// @Tags     tables
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body tableRequest true "table or room"
// @Success  201 {object} response.Response
// @Router   /tables [post]
func (h *TableHandler) Create(c *gin.Context) {
	var req tableRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	t, err := h.tables.Create(c.Request.Context(), vid, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, t)
}

// Update edits a table/room's descriptive fields.
// @Summary  Update a table or room
// @Tags     tables
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "table id"
// @Param    body body tableRequest true "table or room"
// @Success  200 {object} response.Response
// @Router   /tables/{id} [put]
func (h *TableHandler) Update(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req tableRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	t, err := h.tables.Update(c.Request.Context(), vid, id, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, t)
}

type tableStateRequest struct {
	State     string     `json:"state" validate:"required,oneof=available booked seated ordering bill_requested out_of_service"`
	HeldUntil *time.Time `json:"held_until"`
}

// SetState changes a table/room's state (and optional hold time for bookings).
// @Summary  Set a table/room state
// @Tags     tables
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "table id"
// @Param    body body tableStateRequest true "state"
// @Success  200 {object} response.Response
// @Router   /tables/{id}/state [put]
func (h *TableHandler) SetState(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req tableStateRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	t, err := h.tables.SetState(c.Request.Context(), vid, id, domain.TableState(req.State), req.HeldUntil)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, t)
}

// Release reverts a table/room to available immediately.
// @Summary  Release a table/room to available
// @Tags     tables
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "table id"
// @Success  200 {object} response.Response
// @Router   /tables/{id}/release [post]
func (h *TableHandler) Release(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	t, err := h.tables.Release(c.Request.Context(), vid, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, t)
}

// Delete removes a table/room.
// @Summary  Delete a table/room
// @Tags     tables
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "table id"
// @Success  200 {object} response.Response
// @Router   /tables/{id} [delete]
func (h *TableHandler) Delete(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	if err := h.tables.Delete(c.Request.Context(), vid, id); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}
