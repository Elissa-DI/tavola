package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// PlanHandler exposes the platform-admin package catalog: the feature inventory
// and the packages the admin assembles from it.
type PlanHandler struct {
	plans *service.PlanService
}

// NewPlanHandler constructs a PlanHandler.
func NewPlanHandler(plans *service.PlanService) *PlanHandler {
	return &PlanHandler{plans: plans}
}

// ListFeatures returns the master feature catalog.
// @Summary  List the feature catalog
// @Tags     platform
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/features [get]
func (h *PlanHandler) ListFeatures(c *gin.Context) {
	response.OK(c, h.plans.Catalog())
}

// ListPackages returns every package with its features and quotas.
// @Summary  List packages
// @Tags     platform
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/packages [get]
func (h *PlanHandler) ListPackages(c *gin.Context) {
	pkgs, err := h.plans.ListPackages(c.Request.Context())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, pkgs)
}

// GetPackage returns one package.
// @Summary  Get a package
// @Tags     platform
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "package id"
// @Success  200 {object} response.Response
// @Router   /platform/packages/{id} [get]
func (h *PlanHandler) GetPackage(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	pkg, err := h.plans.GetPackage(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, pkg)
}

type packageRequest struct {
	Key          string           `json:"key" validate:"omitempty,max=40"`
	Name         string           `json:"name" validate:"required,min=2,max=80"`
	Description  string           `json:"description" validate:"omitempty,max=400"`
	TierRank     int              `json:"tier_rank"`
	MonthlyCents int64            `json:"monthly_cents" validate:"min=0"`
	AnnualCents  int64            `json:"annual_cents" validate:"min=0"`
	IsDefault    bool             `json:"is_default"`
	Active       bool             `json:"active"`
	Quotas       map[string]int   `json:"quotas"`
	Features     []domain.Feature `json:"features"`
}

// CreatePackage creates a package.
// @Summary  Create a package
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body packageRequest true "package"
// @Success  201 {object} response.Response
// @Router   /platform/packages [post]
func (h *PlanHandler) CreatePackage(c *gin.Context) {
	var req packageRequest
	if !bindJSON(c, &req) {
		return
	}
	pkg, err := h.plans.CreatePackage(c.Request.Context(), service.CreatePackageInput{
		Key: req.Key, Name: req.Name, Description: req.Description, TierRank: req.TierRank,
		MonthlyCents: req.MonthlyCents, AnnualCents: req.AnnualCents, IsDefault: req.IsDefault,
		Active: req.Active, Quotas: req.Quotas, Features: req.Features,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, pkg)
}

// UpdatePackage edits a package's metadata, pricing and quotas.
// @Summary  Update a package
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "package id"
// @Param    body body packageRequest true "package"
// @Success  200 {object} response.Response
// @Router   /platform/packages/{id} [put]
func (h *PlanHandler) UpdatePackage(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req packageRequest
	if !bindJSON(c, &req) {
		return
	}
	pkg, err := h.plans.UpdatePackage(c.Request.Context(), id, service.UpdatePackageInput{
		Name: req.Name, Description: req.Description, TierRank: req.TierRank,
		MonthlyCents: req.MonthlyCents, AnnualCents: req.AnnualCents,
		IsDefault: req.IsDefault, Active: req.Active, Quotas: req.Quotas,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, pkg)
}

// DeletePackage soft-deletes an unused package.
// @Summary  Delete a package
// @Tags     platform
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "package id"
// @Success  200 {object} response.Response
// @Router   /platform/packages/{id} [delete]
func (h *PlanHandler) DeletePackage(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	if err := h.plans.DeletePackage(c.Request.Context(), id); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "package deleted"})
}

type packageFeatureRequest struct {
	Feature domain.Feature `json:"feature" validate:"required"`
	Op      string         `json:"op" validate:"omitempty,oneof=add remove"`
}

// SetFeature adds or removes one optional feature on a package (the matrix cell
// toggle). op defaults to "add".
// @Summary  Toggle a feature on a package
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "package id"
// @Param    body body packageFeatureRequest true "feature"
// @Success  200 {object} response.Response
// @Router   /platform/packages/{id}/features [post]
func (h *PlanHandler) SetFeature(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req packageFeatureRequest
	if !bindJSON(c, &req) {
		return
	}
	var (
		pkg *domain.Package
		err error
	)
	if req.Op == "remove" {
		pkg, err = h.plans.RemoveFeature(c.Request.Context(), id, req.Feature)
	} else {
		pkg, err = h.plans.AddFeature(c.Request.Context(), id, req.Feature)
	}
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, pkg)
}

type moveFeatureRequest struct {
	Feature     domain.Feature `json:"feature" validate:"required"`
	ToPackageID uuid.UUID      `json:"to_package_id" validate:"required"`
}

// MoveFeature moves a feature from this package to another (the "Move to…"
// control), atomically.
// @Summary  Move a feature to another package
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "source package id"
// @Param    body body moveFeatureRequest true "move"
// @Success  200 {object} response.Response
// @Router   /platform/packages/{id}/features/move [post]
func (h *PlanHandler) MoveFeature(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req moveFeatureRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.plans.MoveFeature(c.Request.Context(), req.Feature, id, req.ToPackageID); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "feature moved"})
}
