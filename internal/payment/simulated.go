package payment

import (
	"context"
	"errors"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// SimulatedName is the provider name stored on test payments.
const SimulatedName = "simulated"

// ErrSimulatedNotAllowed is returned when test payments are asked for where real
// money is expected.
var ErrSimulatedNotAllowed = errors.New("simulated payments are not allowed in this environment")

// SimulatedProvider stands in for a real gateway while none is connected. It
// moves no money: it approves every charge, or declines it when the request
// metadata says {"simulate": "decline"}.
type SimulatedProvider struct{}

var _ Provider = (*SimulatedProvider)(nil)

// Name identifies test payments.
func (*SimulatedProvider) Name() string { return SimulatedName }

// Charge approves or declines without contacting anybody.
func (*SimulatedProvider) Charge(_ context.Context, req ChargeRequest) (ChargeResult, error) {
	if req.Metadata["simulate"] == "decline" {
		return ChargeResult{Status: domain.PaymentFailed, Error: "The test payment was declined."}, nil
	}
	return ChargeResult{Status: domain.PaymentSucceeded, ProviderRef: "test_" + req.IdempotencyKey}, nil
}

// Refund always succeeds.
func (*SimulatedProvider) Refund(_ context.Context, req RefundRequest) (RefundResult, error) {
	return RefundResult{Status: domain.PaymentRefunded, ProviderRef: req.ProviderRef}, nil
}

// NewCheckoutProvider picks the provider that charges venues for their plan. It
// is separate from the invoice Registry so a test provider can never settle a
// guest's bill. Irembo Pay or CentriPay is added here: implement Provider,
// return it for its name, and settle late results through the billing service.
func NewCheckoutProvider(name string, allowSimulated bool) (Provider, error) {
	switch name {
	case SimulatedName:
		if !allowSimulated {
			return nil, ErrSimulatedNotAllowed
		}
		return &SimulatedProvider{}, nil
	default:
		return nil, ErrProviderNotConfigured
	}
}
