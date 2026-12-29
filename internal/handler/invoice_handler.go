package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// InvoiceHandler exposes billing: issuing invoices from orders, settling them
// through a payment provider, refunds, and PDF receipts.
type InvoiceHandler struct {
	invoices *service.InvoiceService
}

// NewInvoiceHandler constructs an InvoiceHandler.
func NewInvoiceHandler(s *service.InvoiceService) *InvoiceHandler {
	return &InvoiceHandler{invoices: s}
}

type createInvoiceRequest struct {
	OrderID       string `json:"order_id" validate:"required,uuid"`
	TaxCents      int64  `json:"tax_cents" validate:"omitempty,min=0"`
	TipCents      int64  `json:"tip_cents" validate:"omitempty,min=0"`
	DiscountCents int64  `json:"discount_cents" validate:"omitempty,min=0"`
	GuestName     string `json:"guest_name" validate:"max=160"`
	GuestEmail    string `json:"guest_email" validate:"omitempty,email,max=200"`
	GuestPhone    string `json:"guest_phone" validate:"max=40"`
	Notes         string `json:"notes" validate:"max=1000"`
}

// Create issues an invoice for an order.
// @Summary  Create an invoice for an order
// @Tags     invoices
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body createInvoiceRequest true "invoice"
// @Success  201 {object} response.Response
// @Router   /invoices [post]
func (h *InvoiceHandler) Create(c *gin.Context) {
	var req createInvoiceRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	oid, err := uuid.Parse(req.OrderID)
	if err != nil {
		response.BadRequest(c, "invalid order_id", nil)
		return
	}
	inv, err := h.invoices.CreateForOrder(c.Request.Context(), vid, service.CreateInvoiceInput{
		OrderID: oid, TaxCents: req.TaxCents, TipCents: req.TipCents, DiscountCents: req.DiscountCents,
		GuestName: req.GuestName, GuestEmail: req.GuestEmail, GuestPhone: req.GuestPhone,
		Notes: req.Notes, IssuedBy: &uid,
	})
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.Created(c, inv)
}

// List returns invoices, optionally filtered by status.
// @Summary  List invoices
// @Tags     invoices
// @Produce  json
// @Security BearerAuth
// @Param    status query string false "invoice status"
// @Success  200 {object} response.Response
// @Router   /invoices [get]
func (h *InvoiceHandler) List(c *gin.Context) {
	vid, _ := venueID(c)
	f := repository.InvoiceFilter{Status: domain.InvoiceStatus(c.Query("status"))}
	out, err := h.invoices.List(c.Request.Context(), vid, f)
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, gin.H{"invoices": out})
}

// Get returns one invoice with items and payments.
// @Summary  Get an invoice
// @Tags     invoices
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "invoice id"
// @Success  200 {object} response.Response
// @Router   /invoices/{id} [get]
func (h *InvoiceHandler) Get(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	inv, err := h.invoices.Get(c.Request.Context(), vid, id)
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, inv)
}

type setChargesRequest struct {
	TaxCents      *int64 `json:"tax_cents" validate:"omitempty,min=0"`
	TipCents      *int64 `json:"tip_cents" validate:"omitempty,min=0"`
	DiscountCents *int64 `json:"discount_cents" validate:"omitempty,min=0"`
}

// SetCharges adjusts tax/tip/discount on a payable invoice.
// @Summary  Set invoice charges
// @Tags     invoices
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "invoice id"
// @Param    body body setChargesRequest true "charges"
// @Success  200 {object} response.Response
// @Router   /invoices/{id}/charges [patch]
func (h *InvoiceHandler) SetCharges(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req setChargesRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	inv, err := h.invoices.SetCharges(c.Request.Context(), vid, id, service.SetChargesInput{
		TaxCents: req.TaxCents, TipCents: req.TipCents, DiscountCents: req.DiscountCents,
	})
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, inv)
}

// Void cancels an unpaid invoice.
// @Summary  Void an invoice
// @Tags     invoices
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "invoice id"
// @Success  200 {object} response.Response
// @Router   /invoices/{id}/void [post]
func (h *InvoiceHandler) Void(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	inv, err := h.invoices.Void(c.Request.Context(), vid, id)
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, inv)
}

type payRequest struct {
	Provider       string `json:"provider" validate:"max=40"`
	Method         string `json:"method" validate:"required,oneof=cash card mobile_money bank_transfer other"`
	AmountCents    int64  `json:"amount_cents" validate:"omitempty,min=0"`
	IdempotencyKey string `json:"idempotency_key" validate:"required,max=120"`
	Reference      string `json:"reference" validate:"max=200"`
}

// Pay settles (part of) an invoice through a payment provider.
// @Summary  Pay an invoice
// @Tags     invoices
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "invoice id"
// @Param    body body payRequest true "payment"
// @Success  200 {object} response.Response
// @Router   /invoices/{id}/pay [post]
func (h *InvoiceHandler) Pay(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req payRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	inv, err := h.invoices.Pay(c.Request.Context(), vid, id, service.PayInput{
		Provider: req.Provider, Method: domain.PaymentMethod(req.Method), AmountCents: req.AmountCents,
		IdempotencyKey: req.IdempotencyKey, Reference: req.Reference, CreatedBy: &uid,
	})
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, inv)
}

type refundRequest struct {
	AmountCents int64  `json:"amount_cents" validate:"omitempty,min=0"`
	Reason      string `json:"reason" validate:"max=500"`
}

// Refund returns money from a paid invoice.
// @Summary  Refund an invoice
// @Tags     invoices
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "invoice id"
// @Param    body body refundRequest false "refund"
// @Success  200 {object} response.Response
// @Router   /invoices/{id}/refund [post]
func (h *InvoiceHandler) Refund(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req refundRequest
	if !bindOptionalJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	inv, err := h.invoices.Refund(c.Request.Context(), vid, id, service.RefundInput{
		AmountCents: req.AmountCents, Reason: req.Reason, CreatedBy: &uid,
	})
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, inv)
}

type sendReceiptRequest struct {
	Email string `json:"email" validate:"omitempty,email,max=200"`
}

// SendReceipt (re)emails the PDF receipt.
// @Summary  Send an invoice receipt
// @Tags     invoices
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "invoice id"
// @Param    body body sendReceiptRequest false "email"
// @Success  200 {object} response.Response
// @Router   /invoices/{id}/receipt [post]
func (h *InvoiceHandler) SendReceipt(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req sendReceiptRequest
	if !bindOptionalJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	if err := h.invoices.SendReceipt(c.Request.Context(), vid, id, req.Email); err != nil {
		respondWithDetail(c, err)
		return
	}
	response.OK(c, gin.H{"sent": true})
}

// DownloadReceipt streams the invoice's PDF receipt.
// @Summary  Download an invoice receipt (PDF)
// @Tags     invoices
// @Produce  application/pdf
// @Security BearerAuth
// @Param    id path string true "invoice id"
// @Success  200 {file} binary
// @Router   /invoices/{id}/receipt.pdf [get]
func (h *InvoiceHandler) DownloadReceipt(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	pdf, filename, err := h.invoices.RenderReceipt(c.Request.Context(), vid, id)
	if err != nil {
		respondWithDetail(c, err)
		return
	}
	c.Header("Content-Disposition", "inline; filename=\""+filename+"\"")
	c.Data(http.StatusOK, "application/pdf", pdf)
}
