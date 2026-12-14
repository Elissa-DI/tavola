// Package payment defines the payment-provider abstraction: a stable Provider
// interface the invoice service depends on, a Registry to resolve providers by
// name, and a ManualProvider for payments collected out-of-band (cash, a card
// terminal, a bank transfer). An external gateway (Stripe, Flutterwave, …) is
// added later by implementing Provider and registering it — no other layer
// changes. This is the "base" every concrete integration plugs into.
package payment

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// ErrProviderNotConfigured is returned by a gateway provider that has been
// selected but not given the credentials it needs. It is never silently
// swallowed, so a misconfiguration surfaces instead of appearing to charge.
var ErrProviderNotConfigured = errors.New("payment provider not configured")

// ChargeRequest asks a provider to collect money for an invoice. Providers must
// treat IdempotencyKey as the dedupe key: the same key must never charge twice.
type ChargeRequest struct {
	VenueID        uuid.UUID
	InvoiceID      uuid.UUID
	AmountCents    int64
	Currency       string
	Method         domain.PaymentMethod
	IdempotencyKey string
	Description    string
	Metadata       map[string]any
}

// ChargeResult is a provider's answer to a ChargeRequest.
type ChargeResult struct {
	Status      domain.PaymentStatus // succeeded | pending | failed
	ProviderRef string               // external id (charge/intent/receipt ref)
	Error       string               // populated when Status is failed
}

// RefundRequest asks a provider to return money from a prior charge.
type RefundRequest struct {
	VenueID     uuid.UUID
	InvoiceID   uuid.UUID
	ProviderRef string // the original charge's reference
	AmountCents int64
	Currency    string
	Reason      string
}

// RefundResult is a provider's answer to a RefundRequest.
type RefundResult struct {
	Status      domain.PaymentStatus // refunded | failed
	ProviderRef string
	Error       string
}

// Provider is a payment gateway. Implementations must be safe for concurrent
// use and must honour IdempotencyKey. The invoice service depends only on this
// interface, never on a concrete gateway.
type Provider interface {
	// Name is the stable identifier stored on the payment (e.g. "manual", "stripe").
	Name() string
	// Charge collects AmountCents for the invoice.
	Charge(ctx context.Context, req ChargeRequest) (ChargeResult, error)
	// Refund returns AmountCents from a prior charge.
	Refund(ctx context.Context, req RefundRequest) (RefundResult, error)
}

// Registry resolves providers by name and holds the default used when a payment
// does not name one.
type Registry struct {
	providers map[string]Provider
	def       string
}

// NewRegistry builds a registry from the given providers; def names the default.
func NewRegistry(def string, providers ...Provider) *Registry {
	m := make(map[string]Provider, len(providers))
	for _, p := range providers {
		m[p.Name()] = p
	}
	return &Registry{providers: m, def: def}
}

// Resolve returns the named provider, or the default when name is empty.
// It returns ErrProviderNotConfigured if neither is registered.
func (r *Registry) Resolve(name string) (Provider, error) {
	if name == "" {
		name = r.def
	}
	if p, ok := r.providers[name]; ok {
		return p, nil
	}
	return nil, ErrProviderNotConfigured
}

// Default returns the default provider's name.
func (r *Registry) Default() string { return r.def }

// Names lists the registered provider names.
func (r *Registry) Names() []string {
	out := make([]string, 0, len(r.providers))
	for n := range r.providers {
		out = append(out, n)
	}
	return out
}
