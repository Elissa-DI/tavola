package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// BillingHandler lets a venue compare plans and pay for its own.
type BillingHandler struct {
	billing *service.BillingService
}

// NewBillingHandler constructs a BillingHandler.
func NewBillingHandler(billing *service.BillingService) *BillingHandler {
	return &BillingHandler{billing: billing}
}

// Plans lists the plans the venue can choose from.
// @Summary  List plans
// @Tags     subscription
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /subscription/plans [get]
func (h *BillingHandler) Plans(c *gin.Context) {
	vid, _ := venueID(c)
	out, err := h.billing.Plans(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, out)
}

// Quote prices one plan for the venue and says what would change.
// @Summary  Price a plan change
// @Tags     subscription
// @Produce  json
// @Security BearerAuth
// @Param    package_key query string true "plan key"
// @Param    billing_cycle query string true "monthly or annual"
// @Success  200 {object} response.Response
// @Router   /subscription/quote [get]
func (h *BillingHandler) Quote(c *gin.Context) {
	vid, _ := venueID(c)
	q, err := h.billing.Quote(c.Request.Context(), vid, c.Query("package_key"), domain.BillingCycle(c.Query("billing_cycle")))
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, q)
}

type planRequest struct {
	PackageKey   string `json:"package_key" validate:"required,max=80"`
	BillingCycle string `json:"billing_cycle" validate:"required,oneof=monthly annual"`
}

type checkoutRequest struct {
	planRequest
	IdempotencyKey string `json:"idempotency_key" validate:"required,min=8,max=120"`
}

// Checkout starts a payment. The server sets the price.
// @Summary  Start paying for a plan
// @Tags     subscription
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body checkoutRequest true "plan"
// @Success  201 {object} response.Response
// @Router   /subscription/checkout [post]
func (h *BillingHandler) Checkout(c *gin.Context) {
	var req checkoutRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	p, err := h.billing.Checkout(c.Request.Context(), vid, service.CheckoutInput{
		PackageKey: req.PackageKey, BillingCycle: domain.BillingCycle(req.BillingCycle),
		IdempotencyKey: req.IdempotencyKey, UserID: uid,
	})
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.Created(c, p)
}

type confirmPaymentRequest struct {
	Method string `json:"method" validate:"required,oneof=mobile_money card"`
	// Simulate is read by the test provider only.
	Simulate string `json:"simulate" validate:"omitempty,oneof=approve decline"`
}

// Confirm charges a started payment and activates the plan.
// @Summary  Confirm a plan payment
// @Tags     subscription
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "payment id"
// @Param    body body confirmPaymentRequest true "method"
// @Success  200 {object} response.Response
// @Router   /subscription/payments/{id}/confirm [post]
func (h *BillingHandler) Confirm(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req confirmPaymentRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	p, err := h.billing.Confirm(c.Request.Context(), vid, id, service.ConfirmInput{
		Method: domain.PaymentMethod(req.Method), Decline: req.Simulate == "decline",
	})
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, p)
}

// Payments lists what the venue paid for its plan.
// @Summary  List plan payments
// @Tags     subscription
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /subscription/payments [get]
func (h *BillingHandler) Payments(c *gin.Context) {
	vid, _ := venueID(c)
	out, err := h.billing.Payments(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"payments": out})
}

// Schedule plans a downgrade for the end of the paid period.
// @Summary  Schedule a downgrade
// @Tags     subscription
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body planRequest true "plan"
// @Success  200 {object} response.Response
// @Router   /subscription/scheduled-change [put]
func (h *BillingHandler) Schedule(c *gin.Context) {
	var req planRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	sub, err := h.billing.ScheduleDowngrade(c.Request.Context(), vid, req.PackageKey, domain.BillingCycle(req.BillingCycle))
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, sub)
}

// CancelScheduled keeps the current plan.
// @Summary  Cancel a scheduled downgrade
// @Tags     subscription
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /subscription/scheduled-change [delete]
func (h *BillingHandler) CancelScheduled(c *gin.Context) {
	vid, _ := venueID(c)
	sub, err := h.billing.CancelDowngrade(c.Request.Context(), vid)
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, sub)
}
