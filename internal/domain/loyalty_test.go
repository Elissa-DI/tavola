package domain

import (
	"testing"
	"time"
)

func TestClassifyStage(t *testing.T) {
	cfg := DefaultLifecycleConfig() // regular=5, vip=50000, atRisk=45, churn=120
	cases := []struct {
		name      string
		visits    int
		spent     int64
		daysSince int
		want      GuestStage
	}{
		{"no visits", 0, 0, 0, StageProspect},
		{"one visit", 1, 1000, 2, StageFirstTime},
		{"a few visits", 3, 3000, 10, StageReturning},
		{"frequent", 6, 4000, 10, StageRegular},
		{"high spender", 3, 60000, 10, StageVIP},
		{"recency beats value (at risk)", 10, 90000, 50, StageAtRisk},
		{"recency beats value (churned)", 10, 90000, 200, StageChurned},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ClassifyStage(c.visits, c.spent, c.daysSince, cfg); got != c.want {
				t.Fatalf("ClassifyStage = %s, want %s", got, c.want)
			}
		})
	}
}

func TestLifecycleConfigWithDefaults(t *testing.T) {
	c := LifecycleConfig{RegularVisits: 3}.WithDefaults()
	if c.RegularVisits != 3 {
		t.Errorf("explicit value overwritten: %d", c.RegularVisits)
	}
	d := DefaultLifecycleConfig()
	if c.VIPSpendCents != d.VIPSpendCents || c.ChurnDays != d.ChurnDays {
		t.Errorf("zero fields not defaulted: %+v", c)
	}
}

func TestPointsEarnedPoints(t *testing.T) {
	spend := PointsConfig{EarnBasis: "spend", PointsPerUnit: 1, UnitCents: 100}
	if got := spend.EarnedPoints(2550); got != 25 { // 25 whole dollars
		t.Errorf("spend earn = %d, want 25", got)
	}
	if got := spend.EarnedPoints(99); got != 0 {
		t.Errorf("sub-unit earn = %d, want 0", got)
	}
	visit := PointsConfig{EarnBasis: "visit", PointsPerUnit: 10}
	if got := visit.EarnedPoints(99999); got != 10 {
		t.Errorf("visit earn = %d, want 10 (flat)", got)
	}
	if got := (PointsConfig{PointsPerUnit: 0}).EarnedPoints(1000); got != 0 {
		t.Errorf("zero rate earn = %d, want 0", got)
	}
}

func TestTierBestTier(t *testing.T) {
	tc := TierConfig{Basis: "spend", Tiers: []Tier{
		{Name: "Silver", MinCents: 10000, DiscountBps: 300},
		{Name: "Gold", MinCents: 50000, DiscountBps: 700},
		{Name: "Bronze", MinCents: 0, DiscountBps: 0},
	}}
	if best, ok := tc.BestTier(60000, 0); !ok || best.Name != "Gold" {
		t.Errorf("60000 → %v/%v, want Gold", best.Name, ok)
	}
	if best, ok := tc.BestTier(12000, 0); !ok || best.Name != "Silver" {
		t.Errorf("12000 → %v, want Silver", best.Name)
	}
	if best, _ := tc.BestTier(0, 0); best.Name != "Bronze" {
		t.Errorf("0 → %v, want Bronze (min 0)", best.Name)
	}
}

func TestPromotionDiscountFor(t *testing.T) {
	pct := Promotion{Kind: PromoPercent, PercentBps: 1000, MaxDiscountCents: 500} // 10%, capped 5.00
	if got := pct.DiscountFor(3000); got != 300 {
		t.Errorf("10%% of 3000 = %d, want 300", got)
	}
	if got := pct.DiscountFor(10000); got != 500 { // capped
		t.Errorf("capped discount = %d, want 500", got)
	}
	amt := Promotion{Kind: PromoAmount, AmountCents: 1000, MinSpendCents: 5000}
	if got := amt.DiscountFor(4000); got != 0 { // below min spend
		t.Errorf("below min spend = %d, want 0", got)
	}
	if got := amt.DiscountFor(6000); got != 1000 {
		t.Errorf("amount discount = %d, want 1000", got)
	}
	big := Promotion{Kind: PromoAmount, AmountCents: 9000}
	if got := big.DiscountFor(5000); got != 5000 { // never exceeds subtotal
		t.Errorf("over-subtotal discount = %d, want 5000", got)
	}
}

func TestPromotionLive(t *testing.T) {
	p := Promotion{Active: true, UsageLimit: 2, UsedCount: 2}
	if p.Live(time.Now()) {
		t.Error("used-up promotion should not be live")
	}
	p2 := Promotion{Active: false}
	if p2.Live(time.Now()) {
		t.Error("inactive promotion should not be live")
	}
}
