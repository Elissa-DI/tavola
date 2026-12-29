package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	tNow    = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	starter = Package{BaseEntity: BaseEntity{ID: uuid.New()}, TierRank: 1, MonthlyCents: 4900, AnnualCents: 49000}
	pro     = Package{BaseEntity: BaseEntity{ID: uuid.New()}, TierRank: 2, MonthlyCents: 9900, AnnualCents: 99000}
)

// paidSub is a plan paid for daysAgo days ago.
func paidSub(p Package, cycle BillingCycle, daysAgo int) *Subscription {
	start := tNow.Add(-time.Duration(daysAgo) * billingDay)
	end := start.Add(PeriodLength(cycle))
	return &Subscription{
		PackageID: p.ID, State: SubActive, BillingCycle: cycle, Provider: "simulated",
		CurrentPeriodStart: &start, CurrentPeriodEnd: &end, CurrentPeriodPaidCents: p.PriceCents(cycle),
	}
}

func TestBuildQuote(t *testing.T) {
	manual := paidSub(starter, BillingMonthly, 10)
	manual.CurrentPeriodPaidCents = 0
	pastDue := paidSub(starter, BillingMonthly, 33) // ended 3 days ago
	pastDue.State = SubPastDue
	canceled := paidSub(starter, BillingMonthly, 33)
	canceled.State = SubCanceled

	cases := []struct {
		name     string
		sub      *Subscription
		from, to Package
		cycle    BillingCycle
		kind     CheckoutKind
		amount   int64
		start    time.Time
		early    bool
	}{
		{"no plan", nil, starter, starter, BillingMonthly, CheckoutNew, 4900, tNow, false},
		{"upgrade earns unused days", paidSub(starter, BillingMonthly, 10), starter, pro, BillingMonthly, CheckoutUpgrade, 9900 - 4900*20/30, tNow, false},
		{"upgrade from staff-given time earns nothing", manual, starter, pro, BillingMonthly, CheckoutUpgrade, 9900, tNow, false},
		{"monthly to annual", paidSub(starter, BillingMonthly, 15), starter, starter, BillingAnnual, CheckoutUpgrade, 49000 - 2450, tNow, false},
		{"lower tier waits", paidSub(pro, BillingMonthly, 10), pro, starter, BillingMonthly, CheckoutDowngrade, 0, tNow.Add(20 * billingDay), false},
		{"annual to monthly waits even for a higher tier", paidSub(starter, BillingAnnual, 10), starter, pro, BillingMonthly, CheckoutDowngrade, 0, tNow.Add(355 * billingDay), false},
		{"renewal in window extends", paidSub(starter, BillingMonthly, 20), starter, starter, BillingMonthly, CheckoutRenewal, 4900, tNow.Add(10 * billingDay), false},
		{"renewal too early", paidSub(starter, BillingMonthly, 1), starter, starter, BillingMonthly, CheckoutRenewal, 4900, tNow.Add(29 * billingDay), true},
		{"late renewal pays for the grace days", pastDue, starter, starter, BillingMonthly, CheckoutRenewal, 4900, tNow.Add(-3 * billingDay), false},
		{"switching inside grace pays for it too", pastDue, starter, pro, BillingMonthly, CheckoutNew, 9900, tNow.Add(-3 * billingDay), false},
		{"canceled starts fresh", canceled, starter, starter, BillingMonthly, CheckoutRenewal, 4900, tNow, false},
		{"long ended starts fresh", paidSub(starter, BillingMonthly, 60), starter, starter, BillingMonthly, CheckoutRenewal, 4900, tNow, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			from := c.from
			q := BuildQuote(c.sub, &from, c.to, c.cycle, tNow)
			if q.Kind != c.kind || q.AmountCents != c.amount {
				t.Errorf("got %s %d, want %s %d", q.Kind, q.AmountCents, c.kind, c.amount)
			}
			if !q.PeriodStart.Equal(c.start) || !q.PeriodEnd.Equal(c.start.Add(PeriodLength(c.cycle))) {
				t.Errorf("period %s to %s, want start %s", q.PeriodStart, q.PeriodEnd, c.start)
			}
			if (q.RenewsFrom != nil) != c.early {
				t.Errorf("renews from = %v, want early=%v", q.RenewsFrom, c.early)
			}
		})
	}
}

func TestApplyPaymentRenewalKeepsCreditFair(t *testing.T) {
	sub := paidSub(starter, BillingMonthly, 20)
	q := BuildQuote(sub, &starter, starter, BillingMonthly, tNow)
	sub.ApplyPayment(SubscriptionPayment{
		PackageID: starter.ID, BillingCycle: BillingMonthly, Kind: q.Kind,
		PriceCents: q.PriceCents, PeriodStart: q.PeriodStart, PeriodEnd: q.PeriodEnd,
	})
	// 40 of 60 paid days are left, out of two payments.
	if got, want := sub.UnusedCents(tNow), int64(9800*40/60); got != want {
		t.Errorf("unused = %d, want %d", got, want)
	}
}

func TestLapseAppliesScheduledPlanWithoutFreeTime(t *testing.T) {
	sub := paidSub(pro, BillingMonthly, 30)
	end := *sub.CurrentPeriodEnd
	id := starter.ID
	sub.PendingPackageID, sub.PendingBillingCycle, sub.PendingChangeAt = &id, BillingMonthly, &end
	sub.Lapse()
	if sub.PackageID != starter.ID || sub.State != SubPastDue || sub.PendingPackageID != nil {
		t.Fatalf("unexpected subscription after lapse: %+v", sub)
	}
	if !sub.GraceUntil.Equal(end.Add(RenewalGrace)) {
		t.Errorf("grace until %s", sub.GraceUntil)
	}
	if sub.UnusedCents(tNow) != 0 {
		t.Error("an unpaid period must not earn credit")
	}
}

func TestPaymentBasedOn(t *testing.T) {
	sub := paidSub(starter, BillingMonthly, 5)
	from := sub.PackageID
	p := SubscriptionPayment{FromPackageID: &from, FromBillingCycle: sub.BillingCycle, FromState: sub.State, FromPeriodEnd: sub.CurrentPeriodEnd}
	if !p.BasedOn(sub) {
		t.Error("unchanged plan should match")
	}
	moved := *sub
	moved.PackageID = pro.ID
	if p.BasedOn(&moved) || p.BasedOn(nil) {
		t.Error("a changed plan must not match")
	}
	if !(SubscriptionPayment{}).BasedOn(nil) || (SubscriptionPayment{}).BasedOn(sub) {
		t.Error("a first plan must only match a venue without one")
	}
}

func TestPlanEntitlementsDropsFeaturesWithoutTheirRequirement(t *testing.T) {
	shiftsOnly := &Package{Features: []Feature{FeatureShifts}}
	if PlanEntitlements(uuid.New(), shiftsOnly, nil).Allows(FeatureShifts) {
		t.Error("shifts must not count on a plan without staff")
	}
	lapsed := &Subscription{State: SubCanceled, Grants: []Feature{FeatureStaff}}
	if !PlanEntitlements(uuid.New(), shiftsOnly, lapsed).Allows(FeatureShifts) {
		t.Error("a granted requirement counts, whatever the old state")
	}
}
