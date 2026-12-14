package payment

import (
	"context"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// GatewayConfig holds the credentials an online payment gateway needs.
type GatewayConfig struct {
	Name          string // provider name stored on payments, e.g. "stripe"
	APIKey        string // secret key for server-side API calls
	WebhookSecret string // for verifying asynchronous status callbacks
}

// Configured reports whether the gateway has the credentials to operate.
func (c GatewayConfig) Configured() bool { return c.APIKey != "" }

// GatewayProvider is the base for integrating a real online payment provider
// (Stripe, Flutterwave, Paystack, …). It is wired only when credentials are
// present. The HTTP calls to the provider's API belong in Charge/Refund below;
// until they are implemented it refuses rather than pretending to charge, so a
// half-finished integration can never silently take or fail money.
//
// To integrate a provider:
//  1. Fill in Charge/Refund with the provider's SDK or REST calls, passing
//     req.IdempotencyKey to the provider's own idempotency mechanism.
//  2. Add a webhook handler that verifies WebhookSecret and reconciles the
//     payment's final status (for asynchronous methods that settle later).
//  3. Register it in the composition root; it then resolves by its Name().
type GatewayProvider struct {
	cfg GatewayConfig
}

// NewGatewayProvider constructs a GatewayProvider from its config.
func NewGatewayProvider(cfg GatewayConfig) *GatewayProvider {
	if cfg.Name == "" {
		cfg.Name = "gateway"
	}
	return &GatewayProvider{cfg: cfg}
}

var _ Provider = (*GatewayProvider)(nil)

// Name identifies the gateway on stored payments.
func (p *GatewayProvider) Name() string { return p.cfg.Name }

// Charge collects money through the gateway. Not yet implemented: see the type
// doc. It returns a failed result wrapping ErrProviderNotConfigured so the
// invoice service records a clean failure instead of a false success.
func (p *GatewayProvider) Charge(_ context.Context, _ ChargeRequest) (ChargeResult, error) {
	return ChargeResult{
		Status: domain.PaymentFailed,
		Error:  "gateway integration not implemented",
	}, ErrProviderNotConfigured
}

// Refund returns money through the gateway. Not yet implemented: see the type doc.
func (p *GatewayProvider) Refund(_ context.Context, _ RefundRequest) (RefundResult, error) {
	return RefundResult{
		Status: domain.PaymentFailed,
		Error:  "gateway integration not implemented",
	}, ErrProviderNotConfigured
}
