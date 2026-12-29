package domain

import "testing"

func TestPayTimingHolds(t *testing.T) {
	cases := []struct {
		rule        PayTiming
		asked, want bool
	}{
		{PayFirst, false, true}, {PayFirst, true, true},
		{PayAfter, false, false}, {PayAfter, true, false},
		{PayAny, false, false}, {PayAny, true, true},
		{"", false, true},
	}
	for _, c := range cases {
		if got := c.rule.Holds(c.asked); got != c.want {
			t.Errorf("%q.Holds(%v) = %v, want %v", c.rule, c.asked, got, c.want)
		}
	}
}
