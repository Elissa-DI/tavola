package payment

import (
	"context"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// ManualProvider records payments taken out-of-band: cash, a card swiped on a
// standalone terminal, mobile money, or a bank transfer the staff confirm. The
// money moves in the real world; this provider just books it, so a charge
// always succeeds immediately. It is the default provider until an online
// gateway is integrated, and remains useful afterwards for in-person payments.
type ManualProvider struct{}

// NewManualProvider constructs a ManualProvider.
func NewManualProvider() *ManualProvider { return &ManualProvider{} }

var _ Provider = (*ManualProvider)(nil)

// Name identifies the provider on stored payments.
func (p *ManualProvider) Name() string { return "manual" }

// Charge books the payment as succeeded. The idempotency key is echoed as the
// reference so a retry with the same key is recognisable; the invoice service's
// unique idempotency index is what actually prevents a double booking.
func (p *ManualProvider) Charge(_ context.Context, req ChargeRequest) (ChargeResult, error) {
	return ChargeResult{
		Status:      domain.PaymentSucceeded,
		ProviderRef: "manual:" + req.IdempotencyKey,
	}, nil
}

// Refund books the reversal as refunded. The money is returned in person.
func (p *ManualProvider) Refund(_ context.Context, req RefundRequest) (RefundResult, error) {
	return RefundResult{
		Status:      domain.PaymentRefunded,
		ProviderRef: req.ProviderRef,
	}, nil
}
