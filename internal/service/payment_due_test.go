package service

import (
	"testing"

	"github.com/google/uuid"
)

func TestPaymentAudience(t *testing.T) {
	cashier, manager, waiter := uuid.New(), uuid.New(), uuid.New()
	all := map[uuid.UUID]bool{cashier: false, manager: true}
	cases := map[string]struct {
		takers map[uuid.UUID]bool
		placer *uuid.UUID
		want   []uuid.UUID
	}{
		"cashiers before managers":      {all, &waiter, []uuid.UUID{cashier}},
		"a guest's order":               {all, nil, []uuid.UUID{cashier}},
		"managers when no cashier":      {map[uuid.UUID]bool{manager: true}, &waiter, []uuid.UUID{manager}},
		"nobody when the placer can":    {all, &manager, nil},
		"nobody when nobody takes them": {nil, &waiter, nil},
	}
	for name, c := range cases {
		got := paymentAudience(c.takers, c.placer)
		if len(got) != len(c.want) || (len(got) == 1 && got[0] != c.want[0]) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}
