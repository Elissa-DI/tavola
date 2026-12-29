package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/payment"
	"github.com/Elissa-DI/tavola/internal/repository"
)

const (
	// checkoutTTL is how long a quoted price can be confirmed.
	checkoutTTL = 30 * time.Minute
	// chargeStaleAfter is when a charge with no recorded outcome may be asked for
	// again. The provider sees the same idempotency key, so it cannot pay twice.
	chargeStaleAfter = time.Minute
	noticeTimeout    = time.Minute
)

// BillingDeps are the collaborators of BillingService.
type BillingDeps struct {
	Billing  repository.BillingRepository
	Subs     repository.SubscriptionRepository
	Packages repository.PackageRepository
	Venues   repository.VenueRepository
	Tx       repository.Tx
	Resolver *EntitlementResolver
	Notifier notification.Notifier
	Mail     *email.Builder
	// Provider charges venues. Nil means online payment is off: plans can still be
	// compared, and Tavola staff assign them.
	Provider   payment.Provider
	Currency   string
	AppBaseURL string
}

// BillingService lets a venue pay for its own plan, applies what was paid, ends
// periods that were not renewed, and tells the venue's owners and managers.
type BillingService struct{ BillingDeps }

// NewBillingService constructs a BillingService.
func NewBillingService(d BillingDeps) *BillingService {
	if d.Currency == "" {
		d.Currency = "USD"
	}
	return &BillingService{d}
}

func (s *BillingService) isTest() bool {
	return s.Provider != nil && s.Provider.Name() == payment.SimulatedName
}

// --- comparing plans ---

// PlanCatalog is what a venue can choose from.
type PlanCatalog struct {
	Packages []domain.Package     `json:"packages"`
	Currency string               `json:"currency"`
	Current  *domain.Subscription `json:"subscription"`
	// CheckoutAvailable is false when no payment provider is connected.
	CheckoutAvailable bool `json:"checkout_available"`
	TestMode          bool `json:"test_mode"`
}

// Plans returns the active packages, cheapest tier first, plus the venue's own
// one even when it is no longer sold.
func (s *BillingService) Plans(ctx context.Context, venueID uuid.UUID) (*PlanCatalog, error) {
	all, err := s.Packages.List(ctx)
	if err != nil {
		return nil, err
	}
	sub, err := s.subscription(ctx, venueID)
	if err != nil {
		return nil, err
	}
	out := &PlanCatalog{
		Packages: []domain.Package{}, Currency: s.Currency, Current: sub,
		CheckoutAvailable: s.Provider != nil, TestMode: s.isTest(),
	}
	for _, p := range all {
		if p.Active || (sub != nil && sub.PackageID == p.ID) {
			out.Packages = append(out.Packages, p)
		}
	}
	sort.SliceStable(out.Packages, func(i, j int) bool {
		return out.Packages[i].TierRank < out.Packages[j].TierRank
	})
	return out, nil
}

// LostFeature is something the venue would no longer have.
type LostFeature struct {
	domain.FeatureDef
	InUse bool `json:"in_use"` // switched on at the moment
}

// QuotaConflict is a limit the venue already exceeds on the other plan.
type QuotaConflict struct {
	Key   string `json:"key"`
	Used  int    `json:"used"`
	Limit int    `json:"limit"`
}

// PlanQuote is the price of a plan and what changes with it.
type PlanQuote struct {
	domain.Quote
	Package        domain.Package      `json:"package"`
	BillingCycle   domain.BillingCycle `json:"billing_cycle"`
	Currency       string              `json:"currency"`
	Gained         []domain.FeatureDef `json:"gained"`
	Lost           []LostFeature       `json:"lost"`
	QuotaConflicts []QuotaConflict     `json:"quota_conflicts"`
}

// Quote prices a plan for the venue as of now.
func (s *BillingService) Quote(ctx context.Context, venueID uuid.UUID, packageKey string, cycle domain.BillingCycle) (*PlanQuote, error) {
	sub, err := s.subscription(ctx, venueID)
	if err != nil {
		return nil, err
	}
	return s.quote(ctx, venueID, sub, packageKey, cycle, time.Now().UTC())
}

func (s *BillingService) quote(ctx context.Context, venueID uuid.UUID, sub *domain.Subscription, packageKey string, cycle domain.BillingCycle, now time.Time) (*PlanQuote, error) {
	if !domain.ValidBillingCycle(cycle) {
		return nil, fmt.Errorf("%w: choose monthly or annual billing", domain.ErrInvalidInput)
	}
	target, err := s.Packages.GetByKey(ctx, packageKey)
	if err != nil {
		return nil, err
	}
	if !target.Active {
		return nil, fmt.Errorf("%w: this plan is no longer sold", domain.ErrInvalidInput)
	}
	if target.PriceCents(cycle) <= 0 {
		return nil, fmt.Errorf("%w: this plan has no online price; contact Tavola to arrange it", domain.ErrInvalidInput)
	}
	var current *domain.Package
	if sub != nil {
		if current, err = s.Packages.GetByID(ctx, sub.PackageID); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
	}
	q := &PlanQuote{
		Quote:   domain.BuildQuote(sub, current, *target, cycle, now),
		Package: *target, BillingCycle: cycle, Currency: s.Currency,
		Gained: []domain.FeatureDef{}, Lost: []LostFeature{}, QuotaConflicts: []QuotaConflict{},
	}

	venue, err := s.Venues.GetByID(ctx, venueID)
	if err != nil {
		return nil, err
	}
	has := domain.ResolveEntitlements(venueID, current, sub, now)
	will := domain.PlanEntitlements(venueID, target, sub)
	for _, def := range domain.FeatureCatalog {
		switch {
		case will.Allows(def.Key) && !has.Allows(def.Key):
			q.Gained = append(q.Gained, def)
		case has.Allows(def.Key) && !will.Allows(def.Key):
			q.Lost = append(q.Lost, LostFeature{FeatureDef: def, InUse: !def.OwnerToggle || domain.FeatureOn(has, *venue, def.Key)})
		}
	}

	usage, err := s.Billing.Usage(ctx, venueID)
	if err != nil {
		return nil, err
	}
	for _, u := range []struct {
		key  string
		used int
	}{{"staff", usage.Staff}, {"stations", usage.Stations}} {
		if limit, limited := target.Quota(u.key); limited && u.used > limit {
			q.QuotaConflicts = append(q.QuotaConflicts, QuotaConflict{Key: u.key, Used: u.used, Limit: limit})
		}
	}
	return q, nil
}

// --- checkout ---

// CheckoutInput starts a payment. The amount is never part of it.
type CheckoutInput struct {
	PackageKey     string
	BillingCycle   domain.BillingCycle
	IdempotencyKey string
	UserID         uuid.UUID
}

// Checkout is step one: it fixes the price and stores a pending payment. The
// same key returns the same payment; the same key for another plan is refused.
func (s *BillingService) Checkout(ctx context.Context, venueID uuid.UUID, in CheckoutInput) (*domain.SubscriptionPayment, error) {
	if s.Provider == nil {
		return nil, fmt.Errorf("%w: online payment is not available yet; contact Tavola to change your plan", domain.ErrInvalidInput)
	}
	var out *domain.SubscriptionPayment
	err := s.locked(ctx, venueID, func(ctx context.Context, sub *domain.Subscription) error {
		now := time.Now().UTC()
		prior, err := s.Billing.GetByIdempotencyKey(ctx, venueID, in.IdempotencyKey)
		if err == nil {
			pkg, err := s.Packages.GetByID(ctx, prior.PackageID)
			if err != nil {
				return err
			}
			if pkg.Key != in.PackageKey || prior.BillingCycle != in.BillingCycle {
				return fmt.Errorf("%w: this checkout was started for a different plan", domain.ErrConflict)
			}
			out = prior
			return nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}

		q, err := s.quote(ctx, venueID, sub, in.PackageKey, in.BillingCycle, now)
		if err != nil {
			return err
		}
		if q.Kind == domain.CheckoutDowngrade {
			return fmt.Errorf("%w: this change starts when your current period ends, so there is nothing to pay now", domain.ErrInvalidInput)
		}
		if q.RenewsFrom != nil {
			return fmt.Errorf("%w: you can renew this plan from %s", domain.ErrInvalidInput, longDate(*q.RenewsFrom))
		}
		if err := s.Billing.ExpirePending(ctx, venueID); err != nil {
			return err
		}
		uid := in.UserID
		out = &domain.SubscriptionPayment{
			ID: uuid.New(), VenueID: venueID, PackageID: q.Package.ID, PackageName: q.Package.Name,
			BillingCycle: in.BillingCycle, Kind: q.Kind, Status: domain.SubPaymentPending,
			Provider: s.Provider.Name(), IsTest: s.isTest(), Currency: s.Currency,
			PriceCents: q.PriceCents, CreditCents: q.CreditCents, AmountCents: q.AmountCents,
			PeriodStart: q.PeriodStart, PeriodEnd: q.PeriodEnd,
			IdempotencyKey: in.IdempotencyKey, CreatedBy: &uid,
			ExpiresAt: now.Add(checkoutTTL), CreatedAt: now, UpdatedAt: now,
		}
		if sub != nil {
			from := sub.PackageID
			out.FromPackageID, out.FromBillingCycle = &from, sub.BillingCycle
			out.FromState, out.FromPeriodEnd = sub.State, sub.CurrentPeriodEnd
		}
		return s.Billing.Create(ctx, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ConfirmInput is step two. Decline only means something to the test provider.
type ConfirmInput struct {
	Method  domain.PaymentMethod
	Decline bool
}

// Confirm charges a pending payment and starts the plan. Repeating it after
// success returns the same payment without charging or notifying again.
func (s *BillingService) Confirm(ctx context.Context, venueID, paymentID uuid.UUID, in ConfirmInput) (*domain.SubscriptionPayment, error) {
	if in.Method != domain.MethodMobileMoney && in.Method != domain.MethodCard {
		return nil, fmt.Errorf("%w: pay with mobile money or a card", domain.ErrInvalidInput)
	}
	pay, err := s.claim(ctx, venueID, paymentID, in.Method)
	if err != nil || pay.Status == domain.SubPaymentSucceeded {
		return pay, err
	}

	// The charge happens outside any transaction: a slow gateway must not hold
	// database locks, and a crash here is recovered by confirming again.
	meta := map[string]any{"purpose": "subscription", "plan": pay.PackageName}
	if in.Decline && s.isTest() {
		meta["simulate"] = "decline"
	}
	res, chargeErr := s.Provider.Charge(ctx, payment.ChargeRequest{
		VenueID: venueID, AmountCents: pay.AmountCents, Currency: pay.Currency, Method: in.Method,
		IdempotencyKey: pay.ID.String(), Description: fmt.Sprintf("Tavola %s, %s", pay.PackageName, pay.BillingCycle),
		Metadata: meta,
	})
	if chargeErr != nil {
		// Unknown outcome: leave it in processing so it can be checked again with
		// the same key, and never report a failure for money that may have moved.
		log.Error().Err(chargeErr).Str("payment", pay.ID.String()).Msg("subscription charge: no answer from provider")
		return nil, fmt.Errorf("%w: the payment provider did not answer. Check this payment again in a minute", domain.ErrPaymentFailed)
	}
	// From here the money may have moved, so a client that hangs up must not stop
	// the result from being recorded.
	return s.Settle(context.WithoutCancel(ctx), venueID, pay.ID, res)
}

// claim takes the payment for charging, or returns it when it already succeeded.
func (s *BillingService) claim(ctx context.Context, venueID, paymentID uuid.UUID, method domain.PaymentMethod) (*domain.SubscriptionPayment, error) {
	var pay *domain.SubscriptionPayment
	var refused error
	err := s.locked(ctx, venueID, func(ctx context.Context, sub *domain.Subscription) error {
		var err error
		if pay, err = s.Billing.Get(ctx, venueID, paymentID); err != nil {
			return err
		}
		now := time.Now().UTC()
		switch pay.Status {
		case domain.SubPaymentSucceeded:
			return nil
		case domain.SubPaymentFailed, domain.SubPaymentExpired:
			return fmt.Errorf("%w: this checkout is closed. Start again to see the current price", domain.ErrConflict)
		case domain.SubPaymentPending:
			if s.Provider == nil || s.Provider.Name() != pay.Provider {
				return fmt.Errorf("%w: this payment method is no longer available. Start again", domain.ErrConflict)
			}
			pkg, err := s.Packages.GetByID(ctx, pay.PackageID)
			if err != nil && !errors.Is(err, domain.ErrNotFound) {
				return err
			}
			stale := pkg == nil || !pkg.Active || pkg.PriceCents(pay.BillingCycle) != pay.PriceCents ||
				!now.Before(pay.ExpiresAt) || !pay.BasedOn(sub)
			if stale {
				// Committed on purpose: the old price must stay closed.
				refused = fmt.Errorf("%w: your plan or its price changed since this checkout started. Start again to see the current price", domain.ErrConflict)
				return s.Billing.ExpirePending(ctx, venueID)
			}
		default: // processing: the provider that started it must finish it
			if s.Provider == nil || s.Provider.Name() != pay.Provider {
				return fmt.Errorf("%w: this payment is still being processed. Contact Tavola if it does not clear", domain.ErrConflict)
			}
		}
		ok, err := s.Billing.Claim(ctx, venueID, paymentID, method, now.Add(-chargeStaleAfter))
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: a payment is already being processed. Give it a minute", domain.ErrConflict)
		}
		pay.Status, pay.Method = domain.SubPaymentProcessing, method
		return nil
	})
	if err == nil {
		err = refused
	}
	if err != nil {
		return nil, err
	}
	return pay, nil
}

// Settle records what the provider said about a charge and, on success, starts
// the plan. A gateway that answers later calls it from its webhook. Only the
// first final answer counts.
func (s *BillingService) Settle(ctx context.Context, venueID, paymentID uuid.UUID, res payment.ChargeResult) (*domain.SubscriptionPayment, error) {
	var pay *domain.SubscriptionPayment
	applied := false
	err := s.locked(ctx, venueID, func(ctx context.Context, sub *domain.Subscription) error {
		var err error
		if pay, err = s.Billing.Get(ctx, venueID, paymentID); err != nil {
			return err
		}
		now := time.Now().UTC()
		pay.ProviderRef = res.ProviderRef
		switch res.Status {
		case domain.PaymentSucceeded:
			pay.Status, pay.PaidAt, pay.Error = domain.SubPaymentSucceeded, &now, ""
		case domain.PaymentPending:
			return nil // still processing; the webhook settles it
		default:
			pay.Status, pay.Error = domain.SubPaymentFailed, res.Error
		}
		won, err := s.Billing.Finish(ctx, pay)
		if err != nil {
			return err
		}
		if !won {
			pay, err = s.Billing.Get(ctx, venueID, paymentID)
			return err
		}
		if pay.Status != domain.SubPaymentSucceeded {
			return nil
		}
		applied = true
		if sub == nil {
			sub = &domain.Subscription{
				BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, VenueID: venueID,
			}
			sub.ApplyPayment(*pay)
			return s.Subs.Create(ctx, sub)
		}
		sub.ApplyPayment(*pay)
		return s.Subs.Update(ctx, sub)
	})
	if err != nil {
		return nil, err
	}
	if pay.Status == domain.SubPaymentFailed {
		return nil, fmt.Errorf("%w: %s", domain.ErrPaymentFailed, firstNonEmpty(pay.Error, "the payment was declined"))
	}
	if applied {
		s.Resolver.Invalidate()
		s.announcePayment(ctx, *pay)
	}
	return pay, nil
}

// Payments returns the venue's payment history.
func (s *BillingService) Payments(ctx context.Context, venueID uuid.UUID) ([]domain.SubscriptionPayment, error) {
	return s.Billing.List(ctx, venueID)
}

// --- scheduled downgrade ---

// ScheduleDowngrade plans a cheaper package or a shorter cycle for the end of
// the paid period.
func (s *BillingService) ScheduleDowngrade(ctx context.Context, venueID uuid.UUID, packageKey string, cycle domain.BillingCycle) (*domain.Subscription, error) {
	err := s.locked(ctx, venueID, func(ctx context.Context, sub *domain.Subscription) error {
		q, err := s.quote(ctx, venueID, sub, packageKey, cycle, time.Now().UTC())
		if err != nil {
			return err
		}
		if q.Kind != domain.CheckoutDowngrade {
			return fmt.Errorf("%w: this plan starts as soon as it is paid for; it cannot be scheduled", domain.ErrInvalidInput)
		}
		id, at := q.Package.ID, q.PeriodStart
		sub.PendingPackageID, sub.PendingBillingCycle, sub.PendingChangeAt = &id, cycle, &at
		return s.Subs.Update(ctx, sub)
	})
	if err != nil {
		return nil, err
	}
	return s.Subs.GetByVenue(ctx, venueID)
}

// CancelDowngrade keeps the current plan.
func (s *BillingService) CancelDowngrade(ctx context.Context, venueID uuid.UUID) (*domain.Subscription, error) {
	err := s.locked(ctx, venueID, func(ctx context.Context, sub *domain.Subscription) error {
		if sub == nil || sub.PendingPackageID == nil {
			return fmt.Errorf("%w: no plan change is scheduled", domain.ErrInvalidInput)
		}
		sub.ClearPendingChange()
		return s.Subs.Update(ctx, sub)
	})
	if err != nil {
		return nil, err
	}
	return s.Subs.GetByVenue(ctx, venueID)
}

// --- period end ---

// RunPeriodEnds ends paid periods that ran out: scheduled downgrades take over
// and the plan waits for payment with a week of grace. Staff-managed plans are
// left alone. Safe to run in several processes: each venue is re-checked under
// its lock.
func (s *BillingService) RunPeriodEnds(ctx context.Context) (int, error) {
	venues, err := s.Billing.DueVenues(ctx, time.Now().UTC())
	if err != nil {
		return 0, err
	}
	n := 0
	for _, venueID := range venues {
		lapsed := false
		err := s.locked(ctx, venueID, func(ctx context.Context, sub *domain.Subscription) error {
			now := time.Now().UTC()
			if sub == nil || sub.State != domain.SubActive || sub.CurrentPeriodEnd == nil ||
				now.Before(*sub.CurrentPeriodEnd) ||
				(sub.Provider == domain.ManualProvider && sub.PendingPackageID == nil) {
				return nil
			}
			sub.Lapse()
			lapsed = true
			return s.Subs.Update(ctx, sub)
		})
		if err != nil {
			log.Error().Err(err).Str("venue", venueID.String()).Msg("subscription period end failed")
			continue
		}
		if !lapsed {
			continue
		}
		n++
		s.Resolver.Invalidate()
		if sub, err := s.Subs.GetByVenue(ctx, venueID); err == nil {
			s.announceLapse(ctx, sub)
		}
	}
	return n, nil
}

// --- telling the venue ---

func (s *BillingService) announcePayment(ctx context.Context, p domain.SubscriptionPayment) {
	first, err := s.Billing.ClaimNotice(ctx, p.ID)
	if err != nil || !first {
		return
	}
	text := fmt.Sprintf("We received %s for the %s plan, billed %s. It runs until %s.",
		money(p.AmountCents, p.Currency), p.PackageName, cycleName(p.BillingCycle), longDate(p.PeriodEnd))
	if p.IsTest {
		text += " This was a test payment; no money moved."
	}
	s.announce(ctx, p.VenueID, "subscription_paid", fmt.Sprintf("Your %s plan is active", p.PackageName), text)
}

// AnnounceAssigned tells the venue that Tavola staff set its plan.
func (s *BillingService) AnnounceAssigned(ctx context.Context, sub *domain.Subscription) {
	name := sub.PackageKey
	if pkg, err := s.Packages.GetByID(ctx, sub.PackageID); err == nil {
		name = pkg.Name
	}
	text := fmt.Sprintf("Tavola set your venue's plan to %s, billed %s.", name, cycleName(sub.BillingCycle))
	if sub.CurrentPeriodEnd != nil {
		text += fmt.Sprintf(" The current period ends on %s.", longDate(*sub.CurrentPeriodEnd))
	}
	s.announce(ctx, sub.VenueID, "subscription_assigned", fmt.Sprintf("Your venue is on the %s plan", name), text)
}

func (s *BillingService) announceLapse(ctx context.Context, sub *domain.Subscription) {
	name := sub.PackageKey
	if pkg, err := s.Packages.GetByID(ctx, sub.PackageID); err == nil {
		name = pkg.Name
	}
	until := time.Now().UTC()
	if sub.GraceUntil != nil {
		until = *sub.GraceUntil
	}
	s.announce(ctx, sub.VenueID, "subscription_ended", "Your plan needs a payment",
		fmt.Sprintf("Your paid period has ended. Pay for the %s plan by %s to keep its extra features. "+
			"Orders, menu, tables and invoices keep working.", name, longDate(until)))
}

// announce emails the owners and notifies owners and managers in the app. It
// runs in the background, after the change is committed, so a slow or failing
// mail server never affects the request that caused it.
func (s *BillingService) announce(ctx context.Context, venueID uuid.UUID, template, title, text string) {
	if s.Notifier == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noticeTimeout)
	go func() {
		defer cancel()
		contacts, err := s.Billing.Contacts(ctx, venueID)
		if err != nil {
			log.Warn().Err(err).Str("venue", venueID.String()).Msg("subscription notice: contacts failed")
			return
		}
		html := s.Mail.Render(s.Mail.Heading(title) + s.Mail.Paragraph(text) +
			s.Mail.Button("View subscription", s.AppBaseURL+"/subscription"))
		link := "/subscription"
		// Everybody in the app first: it is quick, and must not wait for mail.
		for _, channel := range []domain.NotificationChannel{domain.ChannelInApp, domain.ChannelEmail} {
			for _, c := range contacts {
				if channel == domain.ChannelEmail && !c.IsOwner {
					continue
				}
				uid := c.UserID
				if err := s.Notifier.Notify(ctx, notification.Request{
					VenueID: &venueID, UserID: &uid, Email: c.Email,
					Channels: []domain.NotificationChannel{channel},
					Subject:  title, Body: text, HTMLBody: html, Template: template, WebLink: &link,
				}); err != nil {
					log.Warn().Err(err).Str("template", template).Msg("subscription notice failed")
				}
			}
		}
	}()
}

// --- helpers ---

func (s *BillingService) subscription(ctx context.Context, venueID uuid.UUID) (*domain.Subscription, error) {
	sub, err := s.Subs.GetByVenue(ctx, venueID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	return sub, err
}

// locked runs fn in a transaction that holds the venue's plan lock, with the
// subscription as it is under that lock (nil if there is none).
func (s *BillingService) locked(ctx context.Context, venueID uuid.UUID, fn func(ctx context.Context, sub *domain.Subscription) error) error {
	return s.Tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.Billing.LockVenue(ctx, venueID); err != nil {
			return err
		}
		sub, err := s.subscription(ctx, venueID)
		if err != nil {
			return err
		}
		return fn(ctx, sub)
	})
}

func cycleName(c domain.BillingCycle) string {
	if c == domain.BillingAnnual {
		return "yearly"
	}
	return "monthly"
}

func longDate(t time.Time) string { return t.Format("2 January 2006") }
