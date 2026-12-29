package domain

import (
	"slices"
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

func tickets(states ...TicketStatus) []Ticket {
	out := make([]Ticket, 0, len(states))
	for _, s := range states {
		out = append(out, Ticket{Status: s})
	}
	return out
}

func TestDeriveOrderStatus(t *testing.T) {
	cases := []struct {
		tickets []Ticket
		want    OrderStatus
	}{
		{tickets(TicketQueued, TicketQueued), OrderOpen},
		{tickets(TicketPreparing, TicketQueued), OrderInProgress},
		{tickets(TicketServed, TicketQueued), OrderInProgress},
		{tickets(TicketReady, TicketReady), OrderReady},
		{tickets(TicketReady, TicketServed), OrderReady},
		{tickets(TicketServed, TicketServed), OrderServed},
		{tickets(TicketServed, TicketCancelled), OrderServed},
		{tickets(TicketCancelled, TicketQueued), OrderOpen},
		{tickets(TicketCancelled, TicketCancelled), OrderCancelled},
	}
	for _, tc := range cases {
		if got := DeriveOrderStatus(tc.tickets); got != tc.want {
			t.Errorf("%v: got %s, want %s", tc.tickets, got, tc.want)
		}
	}
}

func TestAwaitingWaiter(t *testing.T) {
	waiter := uuid.New()
	drinksWithFood := Ticket{Status: TicketReady, ServeTiming: ServeWithOrder}
	readyFood := Ticket{Status: TicketReady, ServeTiming: ServeImmediate}
	taken := readyFood
	taken.AssignedWaiterID = &waiter

	cases := map[string]struct {
		tickets []Ticket
		want    []int
	}{
		"ready goes out":                        {[]Ticket{readyFood, {Status: TicketQueued}}, []int{0}},
		"drinks wait while food cooks":          {[]Ticket{drinksWithFood, {Status: TicketPreparing}}, nil},
		"drinks go once food is ready":          {[]Ticket{drinksWithFood, readyFood}, []int{0, 1}},
		"drinks go when the food was cancelled": {[]Ticket{drinksWithFood, {Status: TicketCancelled}}, []int{0}},
		"assigned tickets are left alone":       {[]Ticket{taken}, nil},
	}
	for name, tc := range cases {
		if got := AwaitingWaiter(tc.tickets); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestServeTimingFor(t *testing.T) {
	if got := ServeTimingFor(StationBar, ServeWithOrder); got != ServeWithOrder {
		t.Errorf("bar drinks with the food: got %s", got)
	}
	if got := ServeTimingFor(StationBar, ServeImmediate); got != ServeImmediate {
		t.Errorf("bar drinks now: got %s", got)
	}
	if got := ServeTimingFor(StationKitchen, ServeWithOrder); got != ServeImmediate {
		t.Errorf("food never waits for drinks: got %s", got)
	}
}

func TestBillableCentsLeavesOutCancelledTickets(t *testing.T) {
	line := func(c int64) []OrderItem { return []OrderItem{{LineTotalCents: c}} }
	got := BillableCents([]Ticket{
		{Status: TicketServed, Items: line(500)},
		{Status: TicketCancelled, Items: line(900)},
		{Status: TicketQueued, Items: line(250)},
	})
	if got != 750 {
		t.Errorf("got %d, want 750", got)
	}
}

func TestRouteDish(t *testing.T) {
	station := func(active bool) Station {
		return Station{BaseEntity: BaseEntity{ID: uuid.New()}, Active: active}
	}
	kitchen, bar, closed := station(true), station(true), station(false)
	kitchen.Kind, bar.Kind = StationKitchen, StationBar
	all := []Station{bar, kitchen, closed}
	starters, drinks, snacks := uuid.New(), uuid.New(), uuid.New()
	dish := func(cat uuid.UUID, st *Station) MenuItem {
		m := MenuItem{CategoryID: cat}
		if st != nil {
			m.StationID = &st.ID
		}
		return m
	}
	menu := []MenuItem{dish(starters, &kitchen), dish(starters, &kitchen), dish(starters, &bar), dish(drinks, &bar),
		dish(snacks, &bar), dish(snacks, &kitchen)}

	cases := map[string]struct {
		dish     MenuItem
		stations []Station
		want     *Station
	}{
		"own station":                {dish(starters, &bar), all, &bar},
		"none: follow the category":  {dish(starters, nil), all, &kitchen},
		"tie: kitchen wins":          {dish(snacks, nil), all, &kitchen},
		"closed: follow category":    {dish(drinks, &closed), all, &bar},
		"no clue: undecided":         {dish(uuid.New(), nil), all, nil},
		"only one station left":      {dish(uuid.New(), nil), []Station{closed, kitchen}, &kitchen},
		"venue without any stations": {dish(starters, &kitchen), nil, nil},
	}
	for name, tc := range cases {
		got := RouteDish(tc.dish, menu, tc.stations)
		if (got == nil) != (tc.want == nil) || (got != nil && got.ID != tc.want.ID) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}
