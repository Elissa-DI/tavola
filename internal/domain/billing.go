package domain

import (
	"time"

	"github.com/google/uuid"
)

// CheckoutKind is what choosing a plan means for the venue right now.
type CheckoutKind string

const (
	// CheckoutNew starts a plan when nothing paid is running.
	CheckoutNew CheckoutKind = "new"
	// CheckoutRenewal buys another period of the same plan.
	CheckoutRenewal CheckoutKind = "renewal"
	// CheckoutUpgrade replaces the running plan at once, less the unused part.
	CheckoutUpgrade CheckoutKind = "upgrade"
	// CheckoutDowngrade waits for the running period to end; nothing is charged.
	CheckoutDowngrade CheckoutKind = "downgrade"
)

// SubscriptionPaymentStatus is the lifecycle of one checkout.
type SubscriptionPaymentStatus string

const (
	SubPaymentPending    SubscriptionPaymentStatus = "pending"
	SubPaymentProcessing SubscriptionPaymentStatus = "processing"
	SubPaymentSucceeded  SubscriptionPaymentStatus = "succeeded"
	SubPaymentFailed     SubscriptionPaymentStatus = "failed"
	SubPaymentExpired    SubscriptionPaymentStatus = "expired"
)

const (
	billingDay = 24 * time.Hour
	// RenewalWindow is how long before the period ends a plan can be renewed.
	RenewalWindow = 14 * billingDay
	// RenewalGrace is how long optional features outlive an unpaid period. A
	// payment made inside it starts from the old period end, so the grace days are
	// paid for and not given away.
	RenewalGrace = 7 * billingDay
	// ManualProvider marks subscriptions Tavola staff manage by hand. They never
	// lapse on their own.
	ManualProvider = "manual"
)

// SubscriptionPayment is one attempt by a venue to pay for a plan.
type SubscriptionPayment struct {
	ID               uuid.UUID                 `json:"id"`
	VenueID          uuid.UUID                 `json:"venue_id"`
	PackageID        uuid.UUID                 `json:"package_id"`
	PackageName      string                    `json:"package_name"`
	BillingCycle     BillingCycle              `json:"billing_cycle"`
	Kind             CheckoutKind              `json:"kind"`
	Status           SubscriptionPaymentStatus `json:"status"`
	Provider         string                    `json:"provider"`
	ProviderRef      string                    `json:"provider_ref,omitempty"`
	IsTest           bool                      `json:"is_test"`
	Method           PaymentMethod             `json:"method,omitempty"`
	Currency         string                    `json:"currency"`
	PriceCents       int64                     `json:"price_cents"`
	CreditCents      int64                     `json:"credit_cents"`
	AmountCents      int64                     `json:"amount_cents"`
	PeriodStart      time.Time                 `json:"period_start"`
	PeriodEnd        time.Time                 `json:"period_end"`
	FromPackageID    *uuid.UUID                `json:"-"`
	FromBillingCycle BillingCycle              `json:"-"`
	FromState        SubscriptionState         `json:"-"`
	FromPeriodEnd    *time.Time                `json:"-"`
	IdempotencyKey   string                    `json:"-"`
	Error            string                    `json:"error,omitempty"`
	CreatedBy        *uuid.UUID                `json:"created_by,omitempty"`
	ExpiresAt        time.Time                 `json:"expires_at"`
	PaidAt           *time.Time                `json:"paid_at,omitempty"`
	CreatedAt        time.Time                 `json:"created_at"`
	UpdatedAt        time.Time                 `json:"updated_at"`
}

// BasedOn reports whether sub is still the plan this payment was quoted for.
func (p SubscriptionPayment) BasedOn(sub *Subscription) bool {
	if sub == nil || p.FromPackageID == nil {
		return sub == nil && p.FromPackageID == nil
	}
	return *p.FromPackageID == sub.PackageID && p.FromBillingCycle == sub.BillingCycle &&
		p.FromState == sub.State && sameInstant(p.FromPeriodEnd, sub.CurrentPeriodEnd)
}

func sameInstant(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// PeriodLength is how long one billing cycle lasts: 30 or 365 days.
func PeriodLength(c BillingCycle) time.Duration {
	if c == BillingAnnual {
		return 365 * billingDay
	}
	return 30 * billingDay
}

// PriceCents is what one period of the package costs on a cycle. Zero means the
// package is not sold on that cycle: it is arranged with Tavola instead.
func (p Package) PriceCents(c BillingCycle) int64 {
	if c == BillingAnnual {
		return p.AnnualCents
	}
	return p.MonthlyCents
}

// Quote is the price and timing of moving a venue to a plan. It is pure
// arithmetic over what the server holds, so a client can never set a price.
type Quote struct {
	Kind        CheckoutKind `json:"kind"`
	PriceCents  int64        `json:"price_cents"`
	CreditCents int64        `json:"credit_cents"`
	// AmountCents is due now. A downgrade is zero: it is paid when it starts.
	AmountCents int64     `json:"amount_cents"`
	PeriodStart time.Time `json:"period_start"`
	PeriodEnd   time.Time `json:"period_end"`
	// RenewsFrom is set when a renewal is asked for too early.
	RenewsFrom *time.Time `json:"renews_from,omitempty"`
}

// BuildQuote prices moving from the current subscription (nil if none) to
// target. The rules:
//
//   - Nothing paid is running: full price. Within the grace week the period
//     starts where the last one ended; otherwise it starts now.
//   - Same plan: full price, added after the current period.
//   - A dearer plan, or monthly to annual on the same plan: starts now. The price
//     drops by the unused whole days of what was paid for this period.
//   - Anything else: waits for the period to end, with no refund.
func BuildQuote(sub *Subscription, current *Package, target Package, cycle BillingCycle, now time.Time) Quote {
	price := target.PriceCents(cycle)
	length := PeriodLength(cycle)
	q := Quote{Kind: CheckoutNew, PriceCents: price, AmountCents: price, PeriodStart: now, PeriodEnd: now.Add(length)}
	if sub == nil || current == nil {
		return q
	}
	samePlan := sub.PackageID == target.ID && sub.BillingCycle == cycle

	if !sub.InPaidPeriod(now) {
		if samePlan && sub.State != SubTrialing {
			q.Kind = CheckoutRenewal
		}
		if sub.unpaidSince(now) != nil {
			q.PeriodStart = *sub.CurrentPeriodEnd
			q.PeriodEnd = q.PeriodStart.Add(length)
		}
		return q
	}

	end := *sub.CurrentPeriodEnd
	if samePlan {
		q.Kind = CheckoutRenewal
		q.PeriodStart, q.PeriodEnd = end, end.Add(length)
		if opens := end.Add(-RenewalWindow); now.Before(opens) {
			q.RenewsFrom = &opens
		}
		return q
	}

	credit := sub.UnusedCents(now)
	if isUpgrade(*current, sub.BillingCycle, target, cycle) && price > credit {
		q.Kind = CheckoutUpgrade
		q.CreditCents = credit
		q.AmountCents = price - credit
		return q
	}
	q.Kind = CheckoutDowngrade
	q.AmountCents = 0
	q.PeriodStart, q.PeriodEnd = end, end.Add(length)
	return q
}

// isUpgrade: a higher tier that does not shorten the commitment, or the same
// package moving from monthly to annual.
func isUpgrade(from Package, fromCycle BillingCycle, to Package, toCycle BillingCycle) bool {
	if fromCycle == BillingAnnual && toCycle == BillingMonthly {
		return false
	}
	if from.ID == to.ID {
		return fromCycle == BillingMonthly && toCycle == BillingAnnual
	}
	if from.TierRank != to.TierRank {
		return to.TierRank > from.TierRank
	}
	return to.MonthlyCents > from.MonthlyCents
}

// InPaidPeriod reports whether the subscription is active with time left.
func (s Subscription) InPaidPeriod(now time.Time) bool {
	return s.State == SubActive && s.CurrentPeriodEnd != nil && now.Before(*s.CurrentPeriodEnd)
}

// unpaidSince returns the end of the last period while its grace still runs.
func (s Subscription) unpaidSince(now time.Time) *time.Time {
	end := s.CurrentPeriodEnd
	if end == nil || now.Before(*end) || !now.Before(end.Add(RenewalGrace)) {
		return nil
	}
	if s.State != SubActive && s.State != SubPastDue {
		return nil
	}
	return end
}

// UnusedCents is the value of the whole days left in the paid period. Time that
// was not paid through checkout (staff-assigned plans) has no cash value.
func (s Subscription) UnusedCents(now time.Time) int64 {
	if !s.InPaidPeriod(now) || s.CurrentPeriodStart == nil || s.CurrentPeriodPaidCents <= 0 {
		return 0
	}
	total := int64(s.CurrentPeriodEnd.Sub(*s.CurrentPeriodStart) / billingDay)
	left := int64(s.CurrentPeriodEnd.Sub(now) / billingDay)
	if total <= 0 {
		return 0
	}
	if left > total {
		left = total
	}
	return s.CurrentPeriodPaidCents * left / total
}

// ApplyPayment moves the subscription onto what was paid for.
func (s *Subscription) ApplyPayment(p SubscriptionPayment) {
	start, paid := p.PeriodStart, p.PriceCents
	// An early renewal extends the running period, so the span and its value grow
	// together and later credit stays correct.
	if p.Kind == CheckoutRenewal && s.CurrentPeriodEnd != nil && s.CurrentPeriodStart != nil &&
		s.State == SubActive && p.PeriodStart.Equal(*s.CurrentPeriodEnd) {
		start = *s.CurrentPeriodStart
		paid += s.CurrentPeriodPaidCents
	}
	end := p.PeriodEnd
	s.PackageID = p.PackageID
	s.BillingCycle = p.BillingCycle
	s.State = SubActive
	s.Provider = p.Provider
	s.ProviderRef = p.ProviderRef
	s.CurrentPeriodStart, s.CurrentPeriodEnd = &start, &end
	s.CurrentPeriodPaidCents = paid
	s.TrialEndsAt, s.GraceUntil, s.CanceledAt = nil, nil, nil
	s.ClearPendingChange()
}

// ClearPendingChange drops a scheduled downgrade.
func (s *Subscription) ClearPendingChange() {
	s.PendingPackageID, s.PendingBillingCycle, s.PendingChangeAt = nil, "", nil
}

// Lapse ends the paid period: a scheduled downgrade takes over, and the plan
// waits for payment with a grace week counted from the period end.
func (s *Subscription) Lapse() {
	if s.PendingPackageID != nil {
		s.PackageID = *s.PendingPackageID
		s.BillingCycle = s.PendingBillingCycle
	}
	s.ClearPendingChange()
	s.State = SubPastDue
	if s.CurrentPeriodEnd != nil {
		until := s.CurrentPeriodEnd.Add(RenewalGrace)
		s.GraceUntil = &until
	}
	s.CurrentPeriodPaidCents = 0
}

// PlanEntitlements is what the venue would have on a package that is paid for,
// with its own grants and revokes applied. It uses the same rules as
// enforcement, so a feature whose requirement is missing does not count.
func PlanEntitlements(venueID uuid.UUID, pkg *Package, sub *Subscription) Entitlements {
	on := Subscription{}
	if sub != nil {
		on = *sub
	}
	on.State = SubActive
	return ResolveEntitlements(venueID, pkg, &on, time.Time{})
}
