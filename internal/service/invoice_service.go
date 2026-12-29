package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/payment"
	"github.com/Elissa-DI/tavola/internal/receipt"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// InvoiceService turns a served order into a bill, settles it through a payment
// provider (idempotently), and emails the guest a PDF receipt on payment. It
// supports partial payments (splitting a bill by amount), tips, discounts and
// refunds, and marks a fully-paid order completed.
type InvoiceService struct {
	invoices  repository.InvoiceRepository
	orders    repository.OrderRepository
	venues    repository.VenueRepository
	providers *payment.Registry
	notifier  notification.Notifier
	mail      *email.Builder
	brand     receipt.Brand // location/website/support defaults; Name set per venue
	currency  string
	tx        repository.Tx
	observer  InvoicePaidObserver
}

// InvoicePaidObserver is notified after an invoice is fully paid, for
// cross-cutting concerns such as loyalty accrual. Best-effort: it runs after the
// payment has committed and its failures must not affect the payment.
type InvoicePaidObserver interface {
	InvoicePaid(ctx context.Context, venueID uuid.UUID, inv *domain.Invoice)
}

// SetPaidObserver registers an observer notified when an invoice is fully paid.
// Optional; left unset, payment proceeds with no observer.
func (s *InvoiceService) SetPaidObserver(o InvoicePaidObserver) { s.observer = o }

// NewInvoiceService constructs an InvoiceService.
func NewInvoiceService(
	invoices repository.InvoiceRepository,
	orders repository.OrderRepository,
	venues repository.VenueRepository,
	providers *payment.Registry,
	notifier notification.Notifier,
	mail *email.Builder,
	brand receipt.Brand,
	currency string,
	tx repository.Tx,
) *InvoiceService {
	if currency == "" {
		currency = "USD"
	}
	return &InvoiceService{
		invoices: invoices, orders: orders, venues: venues, providers: providers,
		notifier: notifier, mail: mail, brand: brand, currency: currency, tx: tx,
	}
}

// CreateInvoiceInput requests a bill for an order.
type CreateInvoiceInput struct {
	OrderID       uuid.UUID
	TaxCents      int64
	TipCents      int64
	DiscountCents int64
	GuestName     string
	GuestEmail    string
	GuestPhone    string
	Notes         string
	IssuedBy      *uuid.UUID
}

// CreateForOrder issues an invoice for an order, snapshotting its line items and
// computing the total. One active (non-void) invoice is allowed per order.
func (s *InvoiceService) CreateForOrder(ctx context.Context, venueID uuid.UUID, in CreateInvoiceInput) (*domain.Invoice, error) {
	var inv *domain.Invoice
	// The order stays locked while it is billed, so a dish cancelled at the same
	// moment is either left off the bill or refused.
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.orders.LockOrder(ctx, venueID, in.OrderID); err != nil {
			return err
		}
		var err error
		inv, err = s.createForOrder(ctx, venueID, in)
		return err
	})
	return inv, err
}

func (s *InvoiceService) createForOrder(ctx context.Context, venueID uuid.UUID, in CreateInvoiceInput) (*domain.Invoice, error) {
	order, err := s.orders.GetOrder(ctx, venueID, in.OrderID)
	if err != nil {
		return nil, err
	}
	if order.Status == domain.OrderCancelled {
		return nil, fmt.Errorf("%w: a cancelled order cannot be invoiced", domain.ErrInvalidInput)
	}
	if in.TaxCents < 0 || in.TipCents < 0 || in.DiscountCents < 0 {
		return nil, fmt.Errorf("%w: tax, tip and discount cannot be negative", domain.ErrInvalidInput)
	}
	// Reject a second active invoice for the same order.
	if existing, err := s.invoices.GetActiveByOrder(ctx, venueID, in.OrderID); err == nil && existing != nil {
		return nil, fmt.Errorf("%w: this order already has invoice %s", domain.ErrConflict, existing.Number)
	}

	items, err := s.orders.ListItemsByOrder(ctx, order.ID)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	oid := order.ID
	inv := &domain.Invoice{
		BaseEntity:    domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:       venueID,
		OrderID:       &oid,
		Status:        domain.InvoiceOpen,
		Currency:      order.Currency,
		SubtotalCents: order.SubtotalCents,
		TaxCents:      in.TaxCents,
		TipCents:      in.TipCents,
		DiscountCents: in.DiscountCents,
		GuestName:     firstNonEmpty(strings.TrimSpace(in.GuestName), order.GuestName),
		GuestEmail:    strings.TrimSpace(in.GuestEmail),
		GuestPhone:    firstNonEmpty(strings.TrimSpace(in.GuestPhone), order.GuestPhone),
		Notes:         strings.TrimSpace(in.Notes),
		IssuedBy:      in.IssuedBy,
		IssuedAt:      now,
	}
	if inv.Currency == "" {
		inv.Currency = s.currency
	}
	inv.ComputeTotal()

	// Snapshot one invoice line per order item.
	invItems := make([]*domain.InvoiceItem, 0, len(items))
	for _, oi := range items {
		qty := oi.Quantity
		if qty <= 0 {
			qty = 1
		}
		invItems = append(invItems, &domain.InvoiceItem{
			ID:             uuid.New(),
			InvoiceID:      inv.ID,
			VenueID:        venueID,
			Description:    lineDescription(oi),
			Quantity:       oi.Quantity,
			UnitPriceCents: oi.LineTotalCents / int64(qty),
			LineTotalCents: oi.LineTotalCents,
			CreatedAt:      now,
		})
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		n, err := s.invoices.NextNumber(ctx, venueID)
		if err != nil {
			return err
		}
		inv.Number = fmt.Sprintf("INV-%06d", n)
		if err := s.invoices.CreateInvoice(ctx, inv); err != nil {
			return err
		}
		for _, it := range invItems {
			if err := s.invoices.CreateInvoiceItem(ctx, it); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, venueID, inv.ID)
}

// lineDescription renders an order item as a one-line receipt description.
func lineDescription(oi domain.OrderItem) string {
	var b strings.Builder
	b.WriteString(oi.NameSnapshot)
	if oi.VariantName != "" {
		b.WriteString(" (" + oi.VariantName + ")")
	}
	if len(oi.Modifiers) > 0 {
		names := make([]string, 0, len(oi.Modifiers))
		for _, m := range oi.Modifiers {
			names = append(names, m.Name)
		}
		b.WriteString(" + " + strings.Join(names, ", "))
	}
	return b.String()
}

// Get returns an invoice with its items and payments.
func (s *InvoiceService) Get(ctx context.Context, venueID, id uuid.UUID) (*domain.Invoice, error) {
	inv, err := s.invoices.GetInvoice(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	if inv.Items, err = s.invoices.ListItemsByInvoice(ctx, inv.ID); err != nil {
		return nil, err
	}
	if inv.Payments, err = s.invoices.ListPaymentsByInvoice(ctx, inv.ID); err != nil {
		return nil, err
	}
	return inv, nil
}

// List returns the venue's invoices, optionally filtered by status.
func (s *InvoiceService) List(ctx context.Context, venueID uuid.UUID, f repository.InvoiceFilter) ([]domain.Invoice, error) {
	return s.invoices.ListInvoices(ctx, venueID, f)
}

// SetChargesInput adjusts tax/tip/discount on a payable invoice.
type SetChargesInput struct {
	TaxCents      *int64
	TipCents      *int64
	DiscountCents *int64
}

// SetCharges updates tax, tip and/or discount on a draft/open invoice and
// recomputes the total. Only the fields provided are changed.
func (s *InvoiceService) SetCharges(ctx context.Context, venueID, id uuid.UUID, in SetChargesInput) (*domain.Invoice, error) {
	var inv *domain.Invoice
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		var err error
		inv, err = s.setChargesLocked(ctx, venueID, id, in)
		return err
	})
	return inv, err
}

func (s *InvoiceService) setChargesLocked(ctx context.Context, venueID, id uuid.UUID, in SetChargesInput) (*domain.Invoice, error) {
	inv, err := s.invoices.LockInvoice(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	if !inv.Status.Payable() {
		return nil, fmt.Errorf("%w: a %s invoice cannot be edited", domain.ErrInvalidInput, inv.Status)
	}
	if in.TaxCents != nil {
		inv.TaxCents = *in.TaxCents
	}
	if in.TipCents != nil {
		inv.TipCents = *in.TipCents
	}
	if in.DiscountCents != nil {
		inv.DiscountCents = *in.DiscountCents
	}
	if inv.TaxCents < 0 || inv.TipCents < 0 || inv.DiscountCents < 0 {
		return nil, fmt.Errorf("%w: tax, tip and discount cannot be negative", domain.ErrInvalidInput)
	}
	inv.ComputeTotal()
	if inv.AmountPaidCents > 0 && inv.TotalCents <= inv.AmountPaidCents {
		return nil, fmt.Errorf("%w: the total must stay above what is already paid", domain.ErrInvalidInput)
	}
	if err := s.invoices.UpdateInvoice(ctx, inv); err != nil {
		return nil, err
	}
	return s.Get(ctx, venueID, id)
}

// Void cancels an unpaid invoice, freeing the order for a new one.
func (s *InvoiceService) Void(ctx context.Context, venueID, id uuid.UUID) (*domain.Invoice, error) {
	var inv *domain.Invoice
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		var err error
		inv, err = s.voidLocked(ctx, venueID, id)
		return err
	})
	return inv, err
}

func (s *InvoiceService) voidLocked(ctx context.Context, venueID, id uuid.UUID) (*domain.Invoice, error) {
	inv, err := s.invoices.LockInvoice(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	if inv.AmountPaidCents > 0 {
		return nil, fmt.Errorf("%w: a partly/fully paid invoice cannot be voided; refund it instead", domain.ErrInvalidInput)
	}
	if inv.Status == domain.InvoiceVoid {
		return inv, nil
	}
	now := time.Now().UTC()
	inv.Status = domain.InvoiceVoid
	inv.VoidedAt = &now
	if err := s.invoices.UpdateInvoice(ctx, inv); err != nil {
		return nil, err
	}
	return s.Get(ctx, venueID, id)
}

// PayInput is a request to settle (part of) an invoice.
type PayInput struct {
	Provider       string
	Method         domain.PaymentMethod
	AmountCents    int64 // 0 = pay the full remaining balance
	IdempotencyKey string
	Reference      string
	CreatedBy      *uuid.UUID
}

// Pay collects a payment against an invoice through the chosen provider. It is
// idempotent on IdempotencyKey: a repeat with the same key never charges twice.
// Partial amounts are allowed (split payments); when the balance clears, the
// invoice is marked paid and a PDF receipt emailed. The order is completed if it
// was served; one that had to be paid first goes to the stations instead.
func (s *InvoiceService) Pay(ctx context.Context, venueID, id uuid.UUID, in PayInput) (*domain.Invoice, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return nil, fmt.Errorf("%w: an idempotency key is required", domain.ErrInvalidInput)
	}
	if !domain.ValidPaymentMethod(in.Method) {
		return nil, fmt.Errorf("%w: invalid payment method %q", domain.ErrInvalidInput, in.Method)
	}

	// The invoice stays locked while the payment is taken, so two payments (or a
	// payment and an edit) cannot overwrite each other's amounts.
	var inv *domain.Invoice
	var fullyPaid bool
	var declined error
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		var err error
		inv, fullyPaid, declined, err = s.payLocked(ctx, venueID, id, in)
		return err
	})
	if err != nil {
		return nil, err
	}
	if declined != nil {
		return nil, declined
	}
	if fullyPaid {
		// First, because a kitchen may be waiting for this payment.
		if s.observer != nil {
			s.observer.InvoicePaid(context.WithoutCancel(ctx), venueID, inv)
		}
		s.sendReceipt(ctx, venueID, inv.ID, "")
	}
	return s.Get(ctx, venueID, id)
}

// payLocked takes the payment inside the caller's Tx. A declined charge comes
// back as declined, not err, so that its failed payment row is still committed.
func (s *InvoiceService) payLocked(ctx context.Context, venueID, id uuid.UUID, in PayInput) (inv *domain.Invoice, fullyPaid bool, declined, err error) {
	inv, err = s.invoices.LockInvoice(ctx, venueID, id)
	if err != nil {
		return nil, false, nil, err
	}

	// Idempotency: a prior payment with this key decides the outcome.
	if prior, err := s.invoices.GetPaymentByIdempotencyKey(ctx, venueID, in.IdempotencyKey); err == nil && prior != nil {
		if prior.InvoiceID != id {
			return nil, false, nil, fmt.Errorf("%w: this key was used for another invoice", domain.ErrConflict)
		}
		if prior.Status == domain.PaymentFailed {
			return nil, false, nil, fmt.Errorf("%w: this payment already failed; retry with a new key", domain.ErrPaymentFailed)
		}
		return inv, false, nil, nil // already recorded
	}

	if !inv.Status.Payable() {
		return nil, false, nil, fmt.Errorf("%w: a %s invoice cannot take payment", domain.ErrInvalidInput, inv.Status)
	}
	balance := inv.BalanceCents()
	amount := in.AmountCents
	if amount == 0 {
		amount = balance
	}
	if amount <= 0 {
		return nil, false, nil, fmt.Errorf("%w: amount must be positive", domain.ErrInvalidInput)
	}
	if amount > balance {
		return nil, false, nil, fmt.Errorf("%w: amount %d exceeds the balance of %d", domain.ErrInvalidInput, amount, balance)
	}

	prov, err := s.providers.Resolve(in.Provider)
	if err != nil {
		return nil, false, nil, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}

	now := time.Now().UTC()
	res, chargeErr := prov.Charge(ctx, payment.ChargeRequest{
		VenueID: venueID, InvoiceID: inv.ID, AmountCents: amount, Currency: inv.Currency,
		Method: in.Method, IdempotencyKey: in.IdempotencyKey,
		Description: "Invoice " + inv.Number,
		Metadata:    map[string]any{"reference": in.Reference},
	})

	// A declined/errored charge is recorded as a failed payment and surfaced.
	if chargeErr != nil || res.Status == domain.PaymentFailed {
		msg := res.Error
		if chargeErr != nil {
			msg = chargeErr.Error()
		}
		if err := s.invoices.CreatePayment(ctx, &domain.Payment{
			ID: uuid.New(), VenueID: venueID, InvoiceID: inv.ID, Provider: prov.Name(),
			Method: in.Method, AmountCents: amount, Currency: inv.Currency, Status: domain.PaymentFailed,
			ProviderRef: res.ProviderRef, IdempotencyKey: in.IdempotencyKey, Error: msg,
			CreatedBy: in.CreatedBy, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return nil, false, nil, err
		}
		return inv, false, fmt.Errorf("%w: %s", domain.ErrPaymentFailed, msg), nil
	}

	pay := &domain.Payment{
		ID: uuid.New(), VenueID: venueID, InvoiceID: inv.ID, Provider: prov.Name(),
		Method: in.Method, AmountCents: amount, Currency: inv.Currency, Status: res.Status,
		ProviderRef: res.ProviderRef, IdempotencyKey: in.IdempotencyKey, CreatedBy: in.CreatedBy,
		Metadata: map[string]any{"reference": in.Reference}, CreatedAt: now, UpdatedAt: now,
	}
	if res.Status == domain.PaymentSucceeded {
		pay.CapturedAt = &now
	}

	if err := s.invoices.CreatePayment(ctx, pay); err != nil {
		return nil, false, nil, err
	}
	if res.Status != domain.PaymentSucceeded {
		return inv, false, nil, nil // pending (async gateway): invoice settles on webhook later
	}
	inv.AmountPaidCents += amount
	if inv.FullyPaid() {
		inv.Status = domain.InvoicePaid
		inv.PaidAt = &now
		fullyPaid = true
	}
	if err := s.invoices.UpdateInvoice(ctx, inv); err != nil {
		return nil, false, nil, err
	}
	// Served and paid is completed. An order still on its way completes when its
	// last ticket is served.
	if fullyPaid && inv.OrderID != nil {
		if err := s.orders.LockOrder(ctx, venueID, *inv.OrderID); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, false, nil, err
		}
		order, err := s.orders.GetOrder(ctx, venueID, *inv.OrderID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, false, nil, err
		}
		if err == nil {
			if err := s.settleOrder(ctx, order, now); err != nil {
				return nil, false, nil, err
			}
		}
	}
	return inv, fullyPaid, nil, nil
}

// settleOrder records on a locked order that its bill was paid.
func (s *InvoiceService) settleOrder(ctx context.Context, order *domain.Order, now time.Time) error {
	switch {
	case order.AwaitingPayment():
		order.ReleasedAt = &now
	case order.Status == domain.OrderServed:
		order.Status, order.CompletedAt = domain.OrderCompleted, &now
	default:
		return nil
	}
	if err := s.orders.UpdateOrder(ctx, order); err != nil {
		return err
	}
	// Completing frees the table, unless another live order is on it.
	if order.Status == domain.OrderCompleted && order.TableID != nil {
		return s.orders.ReleaseTableIfIdle(ctx, order.VenueID, *order.TableID)
	}
	return nil
}

// RefundInput requests the return of money from a paid invoice.
type RefundInput struct {
	AmountCents int64 // 0 = refund everything paid
	Reason      string
	CreatedBy   *uuid.UUID
}

// Refund returns money to the guest through the original provider and records a
// refund payment (negative amount). When nothing paid remains, the invoice is
// marked refunded.
func (s *InvoiceService) Refund(ctx context.Context, venueID, id uuid.UUID, in RefundInput) (*domain.Invoice, error) {
	var inv *domain.Invoice
	var amount int64
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		var err error
		inv, amount, err = s.refundLocked(ctx, venueID, id, in)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.notifyRefund(ctx, venueID, inv, amount)
	return s.Get(ctx, venueID, id)
}

// refundLocked refunds inside the caller's Tx and returns the refunded amount.
func (s *InvoiceService) refundLocked(ctx context.Context, venueID, id uuid.UUID, in RefundInput) (*domain.Invoice, int64, error) {
	inv, err := s.invoices.LockInvoice(ctx, venueID, id)
	if err != nil {
		return nil, 0, err
	}
	if inv.AmountPaidCents <= 0 {
		return nil, 0, fmt.Errorf("%w: nothing has been paid on this invoice", domain.ErrInvalidInput)
	}
	amount := in.AmountCents
	if amount == 0 {
		amount = inv.AmountPaidCents
	}
	if amount <= 0 || amount > inv.AmountPaidCents {
		return nil, 0, fmt.Errorf("%w: refund amount must be between 1 and %d", domain.ErrInvalidInput, inv.AmountPaidCents)
	}

	// Refund against the most recent succeeded charge's provider/reference.
	payments, err := s.invoices.ListPaymentsByInvoice(ctx, inv.ID)
	if err != nil {
		return nil, 0, err
	}
	var provName, ref string
	for i := len(payments) - 1; i >= 0; i-- {
		if payments[i].Status == domain.PaymentSucceeded {
			provName, ref = payments[i].Provider, payments[i].ProviderRef
			break
		}
	}
	prov, err := s.providers.Resolve(provName)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	res, refErr := prov.Refund(ctx, payment.RefundRequest{
		VenueID: venueID, InvoiceID: inv.ID, ProviderRef: ref, AmountCents: amount,
		Currency: inv.Currency, Reason: in.Reason,
	})
	if refErr != nil || res.Status != domain.PaymentRefunded {
		msg := res.Error
		if refErr != nil {
			msg = refErr.Error()
		}
		return nil, 0, fmt.Errorf("%w: refund declined: %s", domain.ErrPaymentFailed, msg)
	}

	now := time.Now().UTC()
	refund := &domain.Payment{
		ID: uuid.New(), VenueID: venueID, InvoiceID: inv.ID, Provider: prov.Name(),
		Method: domain.MethodOther, AmountCents: -amount, Currency: inv.Currency,
		Status: domain.PaymentRefunded, ProviderRef: res.ProviderRef,
		IdempotencyKey: "refund:" + uuid.NewString(), Error: "", CreatedBy: in.CreatedBy,
		Metadata: map[string]any{"reason": in.Reason}, CapturedAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.invoices.CreatePayment(ctx, refund); err != nil {
		return nil, 0, err
	}
	inv.AmountPaidCents -= amount
	if inv.AmountPaidCents <= 0 {
		inv.Status = domain.InvoiceRefunded
	}
	if err := s.invoices.UpdateInvoice(ctx, inv); err != nil {
		return nil, 0, err
	}
	return inv, amount, nil
}

// SendReceipt (re)sends the PDF receipt for an invoice, optionally to an email
// address overriding the one on the invoice.
func (s *InvoiceService) SendReceipt(ctx context.Context, venueID, id uuid.UUID, toEmail string) error {
	inv, err := s.invoices.GetInvoice(ctx, venueID, id)
	if err != nil {
		return err
	}
	if to := firstNonEmpty(strings.TrimSpace(toEmail), inv.GuestEmail); to == "" {
		return fmt.Errorf("%w: no email address to send the receipt to", domain.ErrInvalidInput)
	}
	s.sendReceipt(ctx, venueID, id, toEmail)
	return nil
}

// RenderReceipt builds the receipt PDF bytes for an invoice (for download).
func (s *InvoiceService) RenderReceipt(ctx context.Context, venueID, id uuid.UUID) ([]byte, string, error) {
	inv, err := s.Get(ctx, venueID, id)
	if err != nil {
		return nil, "", err
	}
	pdf, err := receipt.Generate(receipt.Input{
		Brand: s.brandFor(ctx, venueID), Invoice: *inv, Items: inv.Items, Payments: inv.Payments,
	})
	if err != nil {
		return nil, "", err
	}
	return pdf, "receipt-" + inv.Number + ".pdf", nil
}

// --- notifications ---

// sendReceipt generates the PDF and emails it (plus an SMS note). Best-effort:
// a delivery failure is logged, never blocking the payment.
func (s *InvoiceService) sendReceipt(ctx context.Context, venueID, id uuid.UUID, overrideEmail string) {
	if s.notifier == nil {
		return
	}
	inv, err := s.Get(ctx, venueID, id)
	if err != nil {
		log.Warn().Err(err).Str("invoice", id.String()).Msg("receipt: load failed")
		return
	}
	to := firstNonEmpty(strings.TrimSpace(overrideEmail), inv.GuestEmail)
	brand := s.brandFor(ctx, venueID)

	var attachments []email.Attachment
	if pdf, err := receipt.Generate(receipt.Input{Brand: brand, Invoice: *inv, Items: inv.Items, Payments: inv.Payments}); err != nil {
		log.Warn().Err(err).Str("invoice", inv.Number).Msg("receipt: PDF generation failed")
	} else {
		attachments = []email.Attachment{{
			Filename: "receipt-" + inv.Number + ".pdf", ContentType: "application/pdf", Content: pdf,
		}}
	}

	subject := fmt.Sprintf("Your receipt from %s (%s)", brand.Name, inv.Number)
	channels := []domain.NotificationChannel{}
	if to != "" {
		channels = append(channels, domain.ChannelEmail)
	}
	if inv.GuestPhone != "" {
		channels = append(channels, domain.ChannelSMS)
	}
	if len(channels) == 0 {
		return // nobody to notify
	}
	vid := venueID
	body := fmt.Sprintf("Thank you! Your payment of %s has been received. Receipt %s is attached.",
		money(inv.AmountPaidCents, inv.Currency), inv.Number)
	html := s.mail.Render(
		s.mail.Heading("Payment received") +
			s.mail.Paragraph(fmt.Sprintf("Thank you for your visit to %s.", brand.Name)) +
			s.mail.Paragraph(fmt.Sprintf("We've received your payment of %s. Your receipt (%s) is attached as a PDF.",
				money(inv.TotalCents, inv.Currency), inv.Number)) +
			s.mail.Muted("This receipt was generated automatically and is valid without a signature."))

	if err := s.notifier.Notify(ctx, notification.Request{
		VenueID: &vid, Channels: channels, Email: to, Phone: inv.GuestPhone,
		Subject: subject, Body: body, HTMLBody: html, Template: "payment_receipt",
		Metadata:    map[string]any{"invoice_id": inv.ID.String(), "invoice_number": inv.Number},
		Attachments: attachments,
	}); err != nil {
		log.Warn().Err(err).Str("invoice", inv.Number).Msg("receipt: notification failed")
	}
}

func (s *InvoiceService) notifyRefund(ctx context.Context, venueID uuid.UUID, inv *domain.Invoice, amount int64) {
	if s.notifier == nil || (inv.GuestEmail == "" && inv.GuestPhone == "") {
		return
	}
	brand := s.brandFor(ctx, venueID)
	vid := venueID
	channels := []domain.NotificationChannel{}
	if inv.GuestEmail != "" {
		channels = append(channels, domain.ChannelEmail)
	}
	if inv.GuestPhone != "" {
		channels = append(channels, domain.ChannelSMS)
	}
	body := fmt.Sprintf("A refund of %s has been issued for invoice %s.", money(amount, inv.Currency), inv.Number)
	html := s.mail.Render(
		s.mail.Heading("Refund issued") +
			s.mail.Paragraph(fmt.Sprintf("A refund of %s for invoice %s has been processed by %s.",
				money(amount, inv.Currency), inv.Number, brand.Name)) +
			s.mail.Muted("It may take a few business days to appear, depending on your payment method."))
	if err := s.notifier.Notify(ctx, notification.Request{
		VenueID: &vid, Channels: channels, Email: inv.GuestEmail, Phone: inv.GuestPhone,
		Subject: fmt.Sprintf("Refund for %s", inv.Number), Body: body, HTMLBody: html,
		Template: "payment_refund", Metadata: map[string]any{"invoice_id": inv.ID.String()},
	}); err != nil {
		log.Warn().Err(err).Str("invoice", inv.Number).Msg("refund notification failed")
	}
}

// brandFor builds the receipt/email brand: the venue's name over the configured
// contact defaults.
func (s *InvoiceService) brandFor(ctx context.Context, venueID uuid.UUID) receipt.Brand {
	b := s.brand
	if v, err := s.venues.GetByID(ctx, venueID); err == nil && v != nil {
		b.Name = v.Name
	}
	if b.Name == "" {
		b.Name = "Tavola"
	}
	return b
}

// money formats integer minor units as "USD 12.34".
func money(cents int64, currency string) string {
	if currency == "" {
		currency = "USD"
	}
	neg := cents < 0
	if neg {
		cents = -cents
	}
	s := fmt.Sprintf("%s %d.%02d", currency, cents/100, cents%100)
	if neg {
		return "-" + s
	}
	return s
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
