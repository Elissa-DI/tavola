package handler

import (
	"errors"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// StarterHandler offers suggested rows for lists that are still empty.
type StarterHandler struct {
	starter *service.StarterService
}

// NewStarterHandler constructs a StarterHandler.
func NewStarterHandler(s *service.StarterService) *StarterHandler {
	return &StarterHandler{starter: s}
}

type starterRequest struct {
	Rows []starterPickRequest `json:"rows" validate:"required,min=1,max=50,dive"`
}

type starterPickRequest struct {
	Key   string                   `json:"key" validate:"required,max=60"`
	Name  string                   `json:"name" validate:"required,max=120"`
	Items []starterDishPickRequest `json:"items" validate:"max=50,dive"`
}

type starterDishPickRequest struct {
	Key        string `json:"key" validate:"required,max=60"`
	Name       string `json:"name" validate:"required,max=160"`
	PriceCents int64  `json:"price_cents" validate:"min=0"`
}

// Suggest lists the suggested rows for one kind of list.
// @Summary  Suggested rows for an empty list
// @Tags     starter
// @Produce  json
// @Security BearerAuth
// @Param    kind path string true "menu_categories, stations or tables"
// @Success  200 {object} response.Response
// @Router   /starter/{kind} [get]
func (h *StarterHandler) Suggest(kind domain.StarterKind) gin.HandlerFunc {
	return func(c *gin.Context) {
		vid, _ := venueID(c)
		out, err := h.starter.Suggest(c.Request.Context(), vid, kind)
		if err != nil {
			respondError(c, err)
			return
		}
		response.OK(c, out)
	}
}

// Fill creates the chosen suggestions. Refused with 409 once the list has rows.
// @Summary  Fill an empty list with suggested rows
// @Tags     starter
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    kind path string true "menu_categories, stations or tables"
// @Param    body body starterRequest true "chosen rows"
// @Success  201 {object} response.Response
// @Router   /starter/{kind} [post]
func (h *StarterHandler) Fill(kind domain.StarterKind) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req starterRequest
		if !bindJSON(c, &req) {
			return
		}
		picks := make([]service.StarterPick, 0, len(req.Rows))
		for _, r := range req.Rows {
			p := service.StarterPick{Key: r.Key, Name: r.Name}
			for _, d := range r.Items {
				p.Items = append(p.Items, service.StarterDishPick{Key: d.Key, Name: d.Name, PriceCents: d.PriceCents})
			}
			picks = append(picks, p)
		}
		vid, _ := venueID(c)
		out, err := h.starter.Fill(c.Request.Context(), vid, kind, picks)
		if errors.Is(err, domain.ErrConflict) {
			response.Conflict(c, "this list already has entries, so nothing was added")
			return
		}
		if err != nil {
			respondError(c, err)
			return
		}
		response.Created(c, out)
	}
}
