package domain

import "testing"

func TestCanTransitionTicket(t *testing.T) {
	allow := []struct{ from, to TicketStatus }{
		{TicketQueued, TicketPreparing},
		{TicketQueued, TicketReady}, // a station may mark ready directly
		{TicketPreparing, TicketReady},
		{TicketReady, TicketServed},
		{TicketQueued, TicketCancelled},
		{TicketPreparing, TicketCancelled},
		{TicketReady, TicketCancelled},
	}
	for _, c := range allow {
		if !CanTransitionTicket(c.from, c.to) {
			t.Errorf("expected %s -> %s to be allowed", c.from, c.to)
		}
	}

	deny := []struct{ from, to TicketStatus }{
		{TicketServed, TicketCancelled}, // served is terminal
		{TicketServed, TicketReady},
		{TicketCancelled, TicketPreparing},
		{TicketReady, TicketQueued},     // no going backwards
		{TicketPreparing, TicketQueued}, // no going backwards
		{TicketReady, TicketPreparing},  // no going backwards
		{TicketQueued, TicketServed},    // must be ready before served
	}
	for _, c := range deny {
		if CanTransitionTicket(c.from, c.to) {
			t.Errorf("expected %s -> %s to be denied", c.from, c.to)
		}
	}
}

func TestOrderStatusIsTerminal(t *testing.T) {
	if !OrderCompleted.IsTerminal() || !OrderCancelled.IsTerminal() {
		t.Fatal("completed and cancelled must be terminal")
	}
	for _, s := range []OrderStatus{OrderOpen, OrderInProgress, OrderReady, OrderServed} {
		if s.IsTerminal() {
			t.Fatalf("%s must not be terminal", s)
		}
	}
}

func TestValidOrderType(t *testing.T) {
	for _, ty := range []OrderType{OrderDineIn, OrderTakeaway, OrderRemote} {
		if !ValidOrderType(ty) {
			t.Fatalf("%s should be valid", ty)
		}
	}
	if ValidOrderType(OrderType("catering")) {
		t.Fatal("unknown type should be invalid")
	}
}
