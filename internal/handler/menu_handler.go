package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// MenuHandler exposes admin CRUD for menu categories and items.
type MenuHandler struct {
	menu *service.MenuService
}

// NewMenuHandler constructs a MenuHandler.
func NewMenuHandler(m *service.MenuService) *MenuHandler {
	return &MenuHandler{menu: m}
}

// --- categories ---

type categoryRequest struct {
	Name        string `json:"name" validate:"required,max=120"`
	Description string `json:"description" validate:"max=1000"`
	SortOrder   int    `json:"sort_order"`
	Active      *bool  `json:"active"`
}

func (r categoryRequest) toInput() service.CategoryInput {
	active := true
	if r.Active != nil {
		active = *r.Active
	}
	return service.CategoryInput{Name: r.Name, Description: r.Description, SortOrder: r.SortOrder, Active: active}
}

// ListCategories returns the venue's categories.
// @Summary  List menu categories
// @Tags     menu
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /menu/categories [get]
func (h *MenuHandler) ListCategories(c *gin.Context) {
	vid, _ := venueID(c)
	out, err := h.menu.ListCategories(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"categories": out})
}

// CreateCategory adds a category.
// @Summary  Create a menu category
// @Tags     menu
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body categoryRequest true "category"
// @Success  201 {object} response.Response
// @Router   /menu/categories [post]
func (h *MenuHandler) CreateCategory(c *gin.Context) {
	var req categoryRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	cat, err := h.menu.CreateCategory(c.Request.Context(), vid, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, cat)
}

// UpdateCategory edits a category.
// @Summary  Update a menu category
// @Tags     menu
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "category id"
// @Param    body body categoryRequest true "category"
// @Success  200 {object} response.Response
// @Router   /menu/categories/{id} [put]
func (h *MenuHandler) UpdateCategory(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req categoryRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	cat, err := h.menu.UpdateCategory(c.Request.Context(), vid, id, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, cat)
}

// DeleteCategory removes a category.
// @Summary  Delete a menu category
// @Tags     menu
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "category id"
// @Success  200 {object} response.Response
// @Router   /menu/categories/{id} [delete]
func (h *MenuHandler) DeleteCategory(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	if err := h.menu.DeleteCategory(c.Request.Context(), vid, id); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

// --- items ---

type variantRequest struct {
	Name       string `json:"name" validate:"required,max=120"`
	PriceCents int64  `json:"price_cents" validate:"min=0"`
	SortOrder  int    `json:"sort_order"`
}

type modifierRequest struct {
	Name       string `json:"name" validate:"required,max=120"`
	PriceCents int64  `json:"price_cents" validate:"min=0"`
	SortOrder  int    `json:"sort_order"`
}

type modifierGroupRequest struct {
	Name      string            `json:"name" validate:"required,max=120"`
	MinSelect int               `json:"min_select"`
	MaxSelect int               `json:"max_select"`
	Required  bool              `json:"required"`
	SortOrder int               `json:"sort_order"`
	Modifiers []modifierRequest `json:"modifiers" validate:"dive"`
}

type itemRequest struct {
	CategoryID     string                 `json:"category_id" validate:"required,uuid"`
	StationID      string                 `json:"station_id" validate:"omitempty,uuid"`
	Name           string                 `json:"name" validate:"required,max=160"`
	Description    string                 `json:"description" validate:"max=2000"`
	PriceCents     int64                  `json:"price_cents" validate:"min=0"`
	Currency       string                 `json:"currency" validate:"omitempty,len=3"`
	Available      *bool                  `json:"available"`
	DietaryTags    []string               `json:"dietary_tags" validate:"max=30,dive,max=60"`
	Allergens      []string               `json:"allergens" validate:"max=30,dive,max=60"`
	ImageURL       string                 `json:"image_url" validate:"max=2048"`
	PrepMinutes    int                    `json:"prep_minutes" validate:"min=0"`
	SortOrder      int                    `json:"sort_order"`
	Variants       []variantRequest       `json:"variants" validate:"dive"`
	ModifierGroups []modifierGroupRequest `json:"modifier_groups" validate:"dive"`
}

func (r itemRequest) toInput() service.ItemInput {
	available := true
	if r.Available != nil {
		available = *r.Available
	}
	in := service.ItemInput{
		Name: r.Name, Description: r.Description, PriceCents: r.PriceCents, Currency: r.Currency,
		Available: available, DietaryTags: r.DietaryTags, Allergens: r.Allergens,
		ImageURL: r.ImageURL, PrepMinutes: r.PrepMinutes, SortOrder: r.SortOrder,
	}
	in.CategoryID, _ = uuid.Parse(r.CategoryID)
	if r.StationID != "" {
		if sid, err := uuid.Parse(r.StationID); err == nil {
			in.StationID = &sid
		}
	}
	for _, v := range r.Variants {
		in.Variants = append(in.Variants, domain.MenuVariant{Name: v.Name, PriceCents: v.PriceCents, SortOrder: v.SortOrder})
	}
	for _, g := range r.ModifierGroups {
		mg := domain.MenuModifierGroup{
			Name: g.Name, MinSelect: g.MinSelect, MaxSelect: g.MaxSelect, Required: g.Required, SortOrder: g.SortOrder,
		}
		for _, m := range g.Modifiers {
			mg.Modifiers = append(mg.Modifiers, domain.MenuModifier{Name: m.Name, PriceCents: m.PriceCents, SortOrder: m.SortOrder})
		}
		in.ModifierGroups = append(in.ModifierGroups, mg)
	}
	return in
}

// ListItems returns the venue's items.
// @Summary  List menu items
// @Tags     menu
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /menu/items [get]
func (h *MenuHandler) ListItems(c *gin.Context) {
	vid, _ := venueID(c)
	out, err := h.menu.ListItems(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"items": out})
}

// GetItem returns one item with its variants and modifier groups.
// @Summary  Get a menu item
// @Tags     menu
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "item id"
// @Success  200 {object} response.Response
// @Router   /menu/items/{id} [get]
func (h *MenuHandler) GetItem(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	item, err := h.menu.GetItem(c.Request.Context(), vid, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, item)
}

// CreateItem adds an item.
// @Summary  Create a menu item
// @Tags     menu
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body itemRequest true "item"
// @Success  201 {object} response.Response
// @Router   /menu/items [post]
func (h *MenuHandler) CreateItem(c *gin.Context) {
	var req itemRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	item, err := h.menu.CreateItem(c.Request.Context(), vid, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, item)
}

// UpdateItem edits an item.
// @Summary  Update a menu item
// @Tags     menu
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "item id"
// @Param    body body itemRequest true "item"
// @Success  200 {object} response.Response
// @Router   /menu/items/{id} [put]
func (h *MenuHandler) UpdateItem(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req itemRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	item, err := h.menu.UpdateItem(c.Request.Context(), vid, id, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, item)
}

type itemAvailabilityRequest struct {
	Available *bool `json:"available" validate:"required"`
}

// SetItemAvailability shows or hides a dish, leaving the rest of it untouched.
// @Summary  Set a menu item's availability
// @Tags     menu
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "item id"
// @Param    body body itemAvailabilityRequest true "availability"
// @Success  200 {object} response.Response
// @Router   /menu/items/{id}/availability [patch]
func (h *MenuHandler) SetItemAvailability(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req itemAvailabilityRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	item, err := h.menu.SetItemAvailable(c.Request.Context(), vid, id, *req.Available)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, item)
}

// DeleteItem removes an item.
// @Summary  Delete a menu item
// @Tags     menu
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "item id"
// @Success  200 {object} response.Response
// @Router   /menu/items/{id} [delete]
func (h *MenuHandler) DeleteItem(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	if err := h.menu.DeleteItem(c.Request.Context(), vid, id); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}
