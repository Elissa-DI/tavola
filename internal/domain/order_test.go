package domain

import (
	"testing"

	"github.com/google/uuid"
)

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

func TestTicketHeld(t *testing.T) {
	// A ready, with_order, unassigned ticket is held.
	held := Ticket{Status: TicketReady, ServeTiming: ServeWithOrder}
	if !held.Held() {
		t.Fatal("a ready with_order unassigned ticket should be held")
	}
	// Assigned → released, not held.
	uid := uuid.New()
	assigned := Ticket{Status: TicketReady, ServeTiming: ServeWithOrder, AssignedWaiterID: &uid}
	if assigned.Held() {
		t.Fatal("an assigned ticket is not held")
	}
	// Immediate → never held.
	imm := Ticket{Status: TicketReady, ServeTiming: ServeImmediate}
	if imm.Held() {
		t.Fatal("an immediate ticket is never held")
	}
	// Not ready → not held.
	prep := Ticket{Status: TicketPreparing, ServeTiming: ServeWithOrder}
	if prep.Held() {
		t.Fatal("a non-ready ticket is not held")
	}
}

func TestValidServeTiming(t *testing.T) {
	if !ValidServeTiming(ServeImmediate) || !ValidServeTiming(ServeWithOrder) {
		t.Fatal("immediate and with_order must be valid")
	}
	if ValidServeTiming(ServeTiming("whenever")) {
		t.Fatal("unknown serve timing should be invalid")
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
