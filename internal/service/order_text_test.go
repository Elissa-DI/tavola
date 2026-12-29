package service

import (
	"testing"

	"github.com/Elissa-DI/tavola/internal/domain"
)

func TestOrderPlace(t *testing.T) {
	cases := []struct {
		table string
		kind  domain.OrderType
		guest string
		want  string
	}{
		{"4", domain.OrderDineIn, "Sam", "Table 4"},
		{"T4", domain.OrderDineIn, "", "Table T4"},
		{"The Vault", domain.OrderDineIn, "", "The Vault"},
		{"", domain.OrderTakeaway, "Sam", "Takeaway for Sam"},
		{"", domain.OrderRemote, "", "Coming later"},
	}
	for _, tc := range cases {
		if got := orderPlace(tc.table, tc.kind, tc.guest); got != tc.want {
			t.Errorf("orderPlace(%q, %s, %q) = %q, want %q", tc.table, tc.kind, tc.guest, got, tc.want)
		}
	}
}

func TestCleanPhone(t *testing.T) {
	for _, ok := range []string{"", "+250 788 000 000", "(555) 010-2030", "0788000000"} {
		if _, err := cleanPhone(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"call me", "123", "+250+788000000", "1234567890123456"} {
		if _, err := cleanPhone(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
