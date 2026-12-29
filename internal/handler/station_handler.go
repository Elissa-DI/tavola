package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// StationHandler exposes CRUD for a venue's service stations.
type StationHandler struct {
	stations *service.StationService
}

// NewStationHandler constructs a StationHandler.
func NewStationHandler(s *service.StationService) *StationHandler {
	return &StationHandler{stations: s}
}

type stationRequest struct {
	Name      string `json:"name" validate:"required,max=120"`
	Kind      string `json:"kind" validate:"omitempty,oneof=kitchen bar other"`
	SortOrder int    `json:"sort_order"`
	Active    *bool  `json:"active"`
}

func (r stationRequest) toInput() service.StationInput {
	active := true
	if r.Active != nil {
		active = *r.Active
	}
	return service.StationInput{Name: r.Name, Kind: domain.StationKind(r.Kind), SortOrder: r.SortOrder, Active: active}
}

// List returns the venue's stations.
// @Summary  List stations
// @Tags     stations
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /stations [get]
func (h *StationHandler) List(c *gin.Context) {
	vid, _ := venueID(c)
	out, err := h.stations.List(c.Request.Context(), vid)
	if err != nil {
		respondOrderError(c, err)
		return
	}
	response.OK(c, gin.H{"stations": out})
}

// Create adds a station.
// @Summary  Create a station
// @Tags     stations
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body stationRequest true "station"
// @Success  201 {object} response.Response
// @Router   /stations [post]
func (h *StationHandler) Create(c *gin.Context) {
	var req stationRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	st, err := h.stations.Create(c.Request.Context(), vid, req.toInput())
	if err != nil {
		respondOrderError(c, err)
		return
	}
	response.Created(c, st)
}

// Update edits a station.
// @Summary  Update a station
// @Tags     stations
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "station id"
// @Param    body body stationRequest true "station"
// @Success  200 {object} response.Response
// @Router   /stations/{id} [put]
func (h *StationHandler) Update(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req stationRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	st, err := h.stations.Update(c.Request.Context(), vid, id, req.toInput())
	if err != nil {
		respondOrderError(c, err)
		return
	}
	response.OK(c, st)
}

// Delete removes a station.
// @Summary  Delete a station
// @Tags     stations
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "station id"
// @Success  200 {object} response.Response
// @Router   /stations/{id} [delete]
func (h *StationHandler) Delete(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	if err := h.stations.Delete(c.Request.Context(), vid, id); err != nil {
		respondOrderError(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

type stationStaffRequest struct {
	UserIDs []string `json:"user_ids" validate:"max=200,dive,uuid"`
}

// StaffOptions lists the people who can be assigned to a station.
// @Summary  People who can work at a station
// @Tags     stations
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /stations/staff-options [get]
func (h *StationHandler) StaffOptions(c *gin.Context) {
	vid, _ := venueID(c)
	out, err := h.stations.StaffOptions(c.Request.Context(), vid)
	if err != nil {
		respondOrderError(c, err)
		return
	}
	response.OK(c, gin.H{"staff": out})
}

// SetStaff replaces the people assigned to a station.
// @Summary  Assign staff to a station
// @Tags     stations
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "station id"
// @Param    body body stationStaffRequest true "user ids"
// @Success  200 {object} response.Response
// @Router   /stations/{id}/staff [put]
func (h *StationHandler) SetStaff(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req stationStaffRequest
	if !bindJSON(c, &req) {
		return
	}
	ids := make([]uuid.UUID, 0, len(req.UserIDs))
	for _, v := range req.UserIDs {
		ids = append(ids, uuid.MustParse(v)) // validated above
	}
	vid, _ := venueID(c)
	out, err := h.stations.SetStaff(c.Request.Context(), vid, id, ids)
	if err != nil {
		respondOrderError(c, err)
		return
	}
	response.OK(c, gin.H{"staff": out})
}
