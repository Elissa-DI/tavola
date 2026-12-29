package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// SubscriptionHandler exposes subscription management. The platform-admin
// endpoints attach venues to packages, change state, grant/revoke one-off
// features and drive dedicated-instance provisioning; the venue-owner endpoints
// expose the venue's own entitlements and let the owner toggle entitled features.
type SubscriptionHandler struct {
	subs *service.SubscriptionService
}

// NewSubscriptionHandler constructs a SubscriptionHandler.
func NewSubscriptionHandler(subs *service.SubscriptionService) *SubscriptionHandler {
	return &SubscriptionHandler{subs: subs}
}

// --- platform-admin endpoints ---

// ListSubscriptions returns every venue's subscription.
// @Summary  List subscriptions
// @Tags     platform
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /platform/subscriptions [get]
func (h *SubscriptionHandler) List(c *gin.Context) {
	list, err := h.subs.List(c.Request.Context())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, list)
}

// GetVenueSubscription returns a venue's subscription and resolved entitlements.
// @Summary  Get a venue's subscription
// @Tags     platform
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/subscription [get]
func (h *SubscriptionHandler) GetVenue(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	view, err := h.subs.Get(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, view)
}

type assignRequest struct {
	PackageKey   string `json:"package_key" validate:"required"`
	BillingCycle string `json:"billing_cycle" validate:"omitempty,oneof=monthly annual"`
}

// AssignPackage attaches or changes a venue's package (upgrade/downgrade).
// @Summary  Assign a package to a venue
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Param    body body assignRequest true "assignment"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/subscription [put]
func (h *SubscriptionHandler) Assign(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req assignRequest
	if !bindJSON(c, &req) {
		return
	}
	sub, err := h.subs.Assign(c.Request.Context(), id, service.AssignInput{
		PackageKey:   req.PackageKey,
		BillingCycle: domain.BillingCycle(req.BillingCycle),
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, sub)
}

type stateRequest struct {
	State     string `json:"state" validate:"required,oneof=trialing active past_due canceled"`
	GraceDays *int   `json:"grace_days" validate:"omitempty,min=0,max=90"`
}

// SetState changes a subscription's lifecycle state.
// @Summary  Set subscription state
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Param    body body stateRequest true "state"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/subscription/state [patch]
func (h *SubscriptionHandler) SetState(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req stateRequest
	if !bindJSON(c, &req) {
		return
	}
	sub, err := h.subs.SetState(c.Request.Context(), id, service.SetStateInput{
		State:     domain.SubscriptionState(req.State),
		GraceDays: req.GraceDays,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, sub)
}

type overrideRequest struct {
	Feature domain.Feature `json:"feature" validate:"required"`
}

// Grant hands a single feature to one venue (override its package).
// @Summary  Grant a feature to a venue
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Param    body body overrideRequest true "feature"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/subscription/grant [post]
func (h *SubscriptionHandler) Grant(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req overrideRequest
	if !bindJSON(c, &req) {
		return
	}
	sub, err := h.subs.Grant(c.Request.Context(), id, req.Feature)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, sub)
}

// Revoke pulls a single feature from one venue (override its package).
// @Summary  Revoke a feature from a venue
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Param    body body overrideRequest true "feature"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/subscription/revoke [post]
func (h *SubscriptionHandler) Revoke(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req overrideRequest
	if !bindJSON(c, &req) {
		return
	}
	sub, err := h.subs.Revoke(c.Request.Context(), id, req.Feature)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, sub)
}

// GetProvisioning returns a venue's dedicated-instance state.
// @Summary  Get dedicated-instance provisioning
// @Tags     platform
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/provisioning [get]
func (h *SubscriptionHandler) GetProvisioning(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	p, err := h.subs.GetProvisioning(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, p)
}

// RequestProvisioning marks a dedicated instance as requested (plan-gated).
// @Summary  Request a dedicated instance
// @Tags     platform
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/provisioning/request [post]
func (h *SubscriptionHandler) RequestProvisioning(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	p, err := h.subs.RequestProvisioning(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, p)
}

type provisioningRequest struct {
	Status string `json:"status" validate:"required,oneof=none requested in_progress active failed"`
	Notes  string `json:"notes" validate:"omitempty,max=400"`
}

// SetProvisioning advances a dedicated instance's state.
// @Summary  Set dedicated-instance status
// @Tags     platform
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "venue id"
// @Param    body body provisioningRequest true "status"
// @Success  200 {object} response.Response
// @Router   /platform/venues/{id}/provisioning [patch]
func (h *SubscriptionHandler) SetProvisioning(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req provisioningRequest
	if !bindJSON(c, &req) {
		return
	}
	p, err := h.subs.SetProvisioningStatus(c.Request.Context(), id, service.SetProvisioningInput{
		Status: domain.ProvisioningStatus(req.Status),
		Notes:  req.Notes,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, p)
}

// --- venue-owner endpoints ---

// MySubscription returns the owner's plan, entitlements and per-feature state.
// @Summary  Get my venue's subscription and entitlements
// @Tags     subscription
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /subscription [get]
func (h *SubscriptionHandler) MySubscription(c *gin.Context) {
	vid, ok := venueID(c)
	if !ok {
		response.Unauthorized(c, "no tenant context")
		return
	}
	view, err := h.subs.OwnerView(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, view)
}

type toggleRequest struct {
	Feature domain.Feature `json:"feature" validate:"required"`
	Enabled bool           `json:"enabled"`
}

// ToggleFeature switches an entitled, owner-toggleable feature on or off.
// @Summary  Toggle a feature for my venue
// @Tags     subscription
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body toggleRequest true "toggle"
// @Success  200 {object} response.Response
// @Router   /subscription/toggle [post]
func (h *SubscriptionHandler) ToggleFeature(c *gin.Context) {
	vid, ok := venueID(c)
	if !ok {
		response.Unauthorized(c, "no tenant context")
		return
	}
	var req toggleRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := h.subs.ToggleModule(c.Request.Context(), vid, req.Feature, req.Enabled)
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, view)
}
