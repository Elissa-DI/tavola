package payment

import (
	"context"
	"errors"
	"testing"

	"github.com/Elissa-DI/tavola/internal/domain"
)

func TestCheckoutProviderRefusesSimulatedByDefault(t *testing.T) {
	if p, err := NewCheckoutProvider(SimulatedName, false); p != nil || !errors.Is(err, ErrSimulatedNotAllowed) {
		t.Fatalf("got %v, %v", p, err)
	}
	if p, err := NewCheckoutProvider("irembo", true); p != nil || !errors.Is(err, ErrProviderNotConfigured) {
		t.Fatalf("got %v, %v", p, err)
	}
}

func TestSimulatedCharge(t *testing.T) {
	p, err := NewCheckoutProvider(SimulatedName, true)
	if err != nil {
		t.Fatal(err)
	}
	ok, _ := p.Charge(context.Background(), ChargeRequest{IdempotencyKey: "k"})
	if ok.Status != domain.PaymentSucceeded {
		t.Errorf("approve: %+v", ok)
	}
	no, _ := p.Charge(context.Background(), ChargeRequest{Metadata: map[string]any{"simulate": "decline"}})
	if no.Status != domain.PaymentFailed || no.Error == "" {
		t.Errorf("decline: %+v", no)
	}
}
