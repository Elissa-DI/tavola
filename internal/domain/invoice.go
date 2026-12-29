package domain

import (
	"time"

	"github.com/google/uuid"
)

// InvoiceStatus is the lifecycle of a bill.
//
//	draft    → being assembled, not yet presented
//	open     → presented, awaiting payment (may be partially paid)
//	paid     → fully settled
//	void     → cancelled before payment; frees the order for a new invoice
//	refunded → was paid, then money returned
type InvoiceStatus string

const (
	InvoiceDraft    InvoiceStatus = "draft"
	InvoiceOpen     InvoiceStatus = "open"
	InvoicePaid     InvoiceStatus = "paid"
	InvoiceVoid     InvoiceStatus = "void"
	InvoiceRefunded InvoiceStatus = "refunded"
)

// Payable reports whether the invoice can still take payment.
func (s InvoiceStatus) Payable() bool { return s == InvoiceDraft || s == InvoiceOpen }

// Invoice is a bill for an order: subtotal snapshotted from the order, plus
// tax, tip and discount, settled by one or more payments. Money is integer
// minor units throughout.
type Invoice struct {
	BaseEntity
	VenueID         uuid.UUID     `json:"venue_id"`
	OrderID         *uuid.UUID    `json:"order_id,omitempty"`
	Number          string        `json:"number"`
	Status          InvoiceStatus `json:"status"`
	Currency        string        `json:"currency"`
	SubtotalCents   int64         `json:"subtotal_cents"`
	TaxCents        int64         `json:"tax_cents"`
	TipCents        int64         `json:"tip_cents"`
	DiscountCents   int64         `json:"discount_cents"`
	TotalCents      int64         `json:"total_cents"`
	AmountPaidCents int64         `json:"amount_paid_cents"`
	GuestName       string        `json:"guest_name,omitempty"`
	GuestEmail      string        `json:"guest_email,omitempty"`
	GuestPhone      string        `json:"guest_phone,omitempty"`
	Notes           string        `json:"notes,omitempty"`
	IssuedBy        *uuid.UUID    `json:"issued_by,omitempty"`
	IssuedAt        time.Time     `json:"issued_at"`
	PaidAt          *time.Time    `json:"paid_at,omitempty"`
	VoidedAt        *time.Time    `json:"voided_at,omitempty"`

	// Populated on reads.
	Items    []InvoiceItem `json:"items,omitempty"`
	Payments []Payment     `json:"payments,omitempty"`
	// PaymentMethods is filled on lists: every method that has paid towards it.
	PaymentMethods []PaymentMethod `json:"payment_methods,omitempty"`
}

// ComputeTotal sets TotalCents from the component amounts. Total never goes
// below zero (an over-large discount simply zeroes the bill).
func (i *Invoice) ComputeTotal() {
	t := i.SubtotalCents + i.TaxCents + i.TipCents - i.DiscountCents
	if t < 0 {
		t = 0
	}
	i.TotalCents = t
}

// BalanceCents is the amount still owed (never negative).
func (i Invoice) BalanceCents() int64 {
	b := i.TotalCents - i.AmountPaidCents
	if b < 0 {
		b = 0
	}
	return b
}

// FullyPaid reports whether the balance is cleared.
func (i Invoice) FullyPaid() bool { return i.AmountPaidCents >= i.TotalCents }

// InvoiceItem is one snapshotted line of an invoice.
type InvoiceItem struct {
	ID             uuid.UUID `json:"id"`
	InvoiceID      uuid.UUID `json:"invoice_id"`
	VenueID        uuid.UUID `json:"venue_id"`
	Description    string    `json:"description"`
	Quantity       int       `json:"quantity"`
	UnitPriceCents int64     `json:"unit_price_cents"`
	LineTotalCents int64     `json:"line_total_cents"`
	CreatedAt      time.Time `json:"created_at"`
}

// PaymentStatus is the outcome of a payment attempt.
type PaymentStatus string

const (
	PaymentPending   PaymentStatus = "pending"
	PaymentSucceeded PaymentStatus = "succeeded"
	PaymentFailed    PaymentStatus = "failed"
	PaymentRefunded  PaymentStatus = "refunded"
)

// PaymentMethod is how the guest paid.
type PaymentMethod string

const (
	MethodCash         PaymentMethod = "cash"
	MethodCard         PaymentMethod = "card"
	MethodMobileMoney  PaymentMethod = "mobile_money"
	MethodBankTransfer PaymentMethod = "bank_transfer"
	MethodOther        PaymentMethod = "other"
)

// ValidPaymentMethod reports whether m is a known method.
func ValidPaymentMethod(m PaymentMethod) bool {
	switch m {
	case MethodCash, MethodCard, MethodMobileMoney, MethodBankTransfer, MethodOther:
		return true
	default:
		return false
	}
}

// Payment is one settlement (or refund) against an invoice, collected through a
// payment provider. A refund is a Payment with a negative AmountCents and
// status refunded.
type Payment struct {
	ID             uuid.UUID      `json:"id"`
	VenueID        uuid.UUID      `json:"venue_id"`
	InvoiceID      uuid.UUID      `json:"invoice_id"`
	Provider       string         `json:"provider"`
	Method         PaymentMethod  `json:"method"`
	AmountCents    int64          `json:"amount_cents"`
	Currency       string         `json:"currency"`
	Status         PaymentStatus  `json:"status"`
	ProviderRef    string         `json:"provider_ref,omitempty"`
	IdempotencyKey string         `json:"idempotency_key"`
	Error          string         `json:"error,omitempty"`
	CreatedBy      *uuid.UUID     `json:"created_by,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
	CapturedAt     *time.Time     `json:"captured_at,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}
