package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// SubscriptionService manages a venue's subscription (platform-admin side) and
// exposes the venue's resolved entitlements plus owner feature toggles (venue
// side). It is the one place a venue is attached to a package, moved between
// packages, granted or revoked a one-off feature, or has its state changed, and
// it tracks dedicated-instance provisioning. Every mutation invalidates the
// entitlement resolver so enforcement is immediate.
type SubscriptionService struct {
	subs         repository.SubscriptionRepository
	packages     repository.PackageRepository
	venues       repository.VenueRepository
	provisioning repository.ProvisioningRepository
	resolver     *EntitlementResolver
	billing      *BillingService
}

// NewSubscriptionService constructs a SubscriptionService.
func NewSubscriptionService(
	subs repository.SubscriptionRepository,
	packages repository.PackageRepository,
	venues repository.VenueRepository,
	provisioning repository.ProvisioningRepository,
	resolver *EntitlementResolver,
	billing *BillingService,
) *SubscriptionService {
	return &SubscriptionService{
		subs: subs, packages: packages, venues: venues,
		provisioning: provisioning, resolver: resolver, billing: billing,
	}
}

// --- platform-admin surface ---

// SubscriptionView bundles a venue's subscription with its resolved entitlements
// for the admin console.
type SubscriptionView struct {
	Subscription *domain.Subscription `json:"subscription"`
	Entitlements domain.Entitlements  `json:"entitlements"`
}

// Get returns a venue's subscription and resolved entitlements. A venue with no
// subscription yet returns a nil subscription and a core-only entitlement set.
func (s *SubscriptionService) Get(ctx context.Context, venueID uuid.UUID) (*SubscriptionView, error) {
	ent, err := s.resolver.Resolve(ctx, venueID)
	if err != nil {
		return nil, err
	}
	sub, err := s.subs.GetByVenue(ctx, venueID)
	if err != nil && err != domain.ErrNotFound {
		return nil, err
	}
	if err == domain.ErrNotFound {
		sub = nil
	}
	return &SubscriptionView{Subscription: sub, Entitlements: ent}, nil
}

// List returns every venue's subscription (admin overview).
func (s *SubscriptionService) List(ctx context.Context) ([]domain.Subscription, error) {
	return s.subs.List(ctx)
}

// AssignInput assigns or changes a venue's package.
type AssignInput struct {
	PackageKey   string
	BillingCycle domain.BillingCycle
}

// Assign attaches a venue to a package (by key), creating the subscription on
// first assignment and otherwise changing the package — the upgrade/downgrade
// path. It activates the subscription and sets a period end from the cycle. The
// per-venue grant/revoke overrides are preserved across a package change.
func (s *SubscriptionService) Assign(ctx context.Context, venueID uuid.UUID, in AssignInput) (*domain.Subscription, error) {
	if _, err := s.venues.GetByID(ctx, venueID); err != nil {
		return nil, err
	}
	cycle := in.BillingCycle
	if cycle == "" {
		cycle = domain.BillingMonthly
	}
	if !domain.ValidBillingCycle(cycle) {
		return nil, fmt.Errorf("%w: unknown billing cycle %q", domain.ErrInvalidInput, cycle)
	}
	pkg, err := s.packages.GetByKey(ctx, in.PackageKey)
	if err != nil {
		return nil, err
	}
	if !pkg.Active {
		return nil, fmt.Errorf("%w: package %q is not active", domain.ErrInvalidInput, pkg.Key)
	}
	now := time.Now().UTC()
	periodEnd := now.Add(domain.PeriodLength(cycle))
	changed := false

	err = s.billing.locked(ctx, venueID, func(ctx context.Context, sub *domain.Subscription) error {
		if sub == nil {
			changed = true
			return s.subs.Create(ctx, &domain.Subscription{
				BaseEntity:         domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
				VenueID:            venueID,
				PackageID:          pkg.ID,
				State:              domain.SubActive,
				BillingCycle:       cycle,
				CurrentPeriodStart: &now,
				CurrentPeriodEnd:   &periodEnd,
				Provider:           domain.ManualProvider,
				Grants:             []domain.Feature{},
				Revokes:            []domain.Feature{},
			})
		}
		if alreadyAssigned(sub, pkg.ID, cycle, now) {
			return nil
		}
		changed = true
		sub.PackageID = pkg.ID
		sub.State = domain.SubActive
		sub.BillingCycle = cycle
		sub.CurrentPeriodStart = &now
		sub.CurrentPeriodEnd = &periodEnd
		// Time given by staff was not paid for online, so it earns no credit.
		sub.CurrentPeriodPaidCents = 0
		sub.Provider = domain.ManualProvider
		sub.ProviderRef = ""
		sub.TrialEndsAt = nil
		sub.GraceUntil = nil
		sub.CanceledAt = nil
		sub.ClearPendingChange()
		return s.subs.Update(ctx, sub)
	})
	if err != nil {
		return nil, err
	}
	s.resolver.Invalidate()
	sub, err := s.subs.GetByVenue(ctx, venueID)
	if err != nil {
		return nil, err
	}
	if changed {
		s.billing.AnnounceAssigned(ctx, sub)
	}
	return sub, nil
}

// alreadyAssigned spots a request that changes nothing: a repeat of one that
// just went through, or the plan the venue is itself paying for. Assigning a
// venue's own paid plan again must not hand it to staff and stop it renewing.
func alreadyAssigned(sub *domain.Subscription, packageID uuid.UUID, cycle domain.BillingCycle, now time.Time) bool {
	if sub.PackageID != packageID || sub.BillingCycle != cycle || sub.PendingPackageID != nil || !sub.InPaidPeriod(now) {
		return false
	}
	justStarted := sub.CurrentPeriodStart != nil && now.Sub(*sub.CurrentPeriodStart) < 24*time.Hour
	return sub.Provider != domain.ManualProvider || justStarted
}

// SetStateInput changes a subscription's lifecycle state. GraceDays is only read
// for past_due: nil means the default window, an explicit 0 means no grace
// (optional features drop at once).
type SetStateInput struct {
	State     domain.SubscriptionState
	GraceDays *int
}

// defaultGraceDays is the past_due grace window when the caller omits one.
const defaultGraceDays = 7

// SetState moves a subscription between states. past_due sets a grace window
// (default 7 days, or the caller's GraceDays) during which optional features
// still apply; canceled stamps canceled_at and drops optional features at once.
func (s *SubscriptionService) SetState(ctx context.Context, venueID uuid.UUID, in SetStateInput) (*domain.Subscription, error) {
	if !domain.ValidSubscriptionState(in.State) {
		return nil, fmt.Errorf("%w: unknown subscription state %q", domain.ErrInvalidInput, in.State)
	}
	now := time.Now().UTC()
	return s.change(ctx, venueID, func(sub *domain.Subscription) {
		sub.State = in.State
		// Staff switching a plan back on after its period ran out take it over, or
		// the next period check would end it again.
		if (in.State == domain.SubActive || in.State == domain.SubTrialing) &&
			sub.CurrentPeriodEnd != nil && !now.Before(*sub.CurrentPeriodEnd) {
			sub.Provider = domain.ManualProvider
		}
		switch in.State {
		case domain.SubPastDue:
			days := defaultGraceDays
			if in.GraceDays != nil {
				days = *in.GraceDays
			}
			grace := now.Add(time.Duration(days) * 24 * time.Hour)
			sub.GraceUntil = &grace
			sub.CanceledAt = nil
		case domain.SubCanceled:
			sub.CanceledAt = &now
			sub.GraceUntil = nil
		default:
			sub.GraceUntil = nil
			sub.CanceledAt = nil
		}
	})
}

// change edits an existing subscription under the venue's plan lock, so staff
// edits and a payment landing at the same moment cannot overwrite each other.
func (s *SubscriptionService) change(ctx context.Context, venueID uuid.UUID, edit func(sub *domain.Subscription)) (*domain.Subscription, error) {
	err := s.billing.locked(ctx, venueID, func(ctx context.Context, sub *domain.Subscription) error {
		if sub == nil {
			return domain.ErrNotFound
		}
		edit(sub)
		return s.subs.Update(ctx, sub)
	})
	if err != nil {
		return nil, err
	}
	s.resolver.Invalidate()
	return s.subs.GetByVenue(ctx, venueID)
}

// Grant hands a single optional feature to one venue without editing its package.
func (s *SubscriptionService) Grant(ctx context.Context, venueID uuid.UUID, feature domain.Feature) (*domain.Subscription, error) {
	return s.overrideFeature(ctx, venueID, feature, true)
}

// Revoke pulls a single feature from one venue (overriding its package).
func (s *SubscriptionService) Revoke(ctx context.Context, venueID uuid.UUID, feature domain.Feature) (*domain.Subscription, error) {
	return s.overrideFeature(ctx, venueID, feature, false)
}

func (s *SubscriptionService) overrideFeature(ctx context.Context, venueID uuid.UUID, feature domain.Feature, grant bool) (*domain.Subscription, error) {
	if !domain.IsOptionalFeature(feature) {
		return nil, fmt.Errorf("%w: %q is not a sellable optional feature", domain.ErrInvalidInput, feature)
	}
	return s.change(ctx, venueID, func(sub *domain.Subscription) {
		// A feature lives in exactly one override list; adding to one clears the other.
		sub.Grants = removeFeature(sub.Grants, feature)
		sub.Revokes = removeFeature(sub.Revokes, feature)
		if grant {
			sub.Grants = append(sub.Grants, feature)
		} else {
			sub.Revokes = append(sub.Revokes, feature)
		}
	})
}

// --- dedicated-instance provisioning (platform) ---

// RequestProvisioning marks a venue's dedicated instance as requested. It
// refuses unless the venue's plan includes the dedicated-instance feature.
func (s *SubscriptionService) RequestProvisioning(ctx context.Context, venueID uuid.UUID) (*domain.Provisioning, error) {
	ent, err := s.resolver.Resolve(ctx, venueID)
	if err != nil {
		return nil, err
	}
	if !ent.Allows(domain.FeatureDedicated) {
		return nil, fmt.Errorf("%w: a dedicated instance requires a plan that includes it", domain.ErrUpgradeRequired)
	}
	now := time.Now().UTC()
	p := &domain.Provisioning{VenueID: venueID, Status: domain.ProvisioningRequested, RequestedAt: &now}
	if err := s.provisioning.Upsert(ctx, p); err != nil {
		return nil, err
	}
	return s.provisioning.Get(ctx, venueID)
}

// SetProvisioningInput advances a dedicated instance's state.
type SetProvisioningInput struct {
	Status domain.ProvisioningStatus
	Notes  string
}

// SetProvisioningStatus advances the provisioning lifecycle (staff-driven; the
// infra automation that would do this itself is deferred).
func (s *SubscriptionService) SetProvisioningStatus(ctx context.Context, venueID uuid.UUID, in SetProvisioningInput) (*domain.Provisioning, error) {
	if !domain.ValidProvisioningStatus(in.Status) {
		return nil, fmt.Errorf("%w: unknown provisioning status %q", domain.ErrInvalidInput, in.Status)
	}
	cur, err := s.provisioning.Get(ctx, venueID)
	if err != nil && err != domain.ErrNotFound {
		return nil, err
	}
	p := &domain.Provisioning{VenueID: venueID, Status: in.Status, Notes: in.Notes}
	if cur != nil {
		p.RequestedAt = cur.RequestedAt
		p.ActivatedAt = cur.ActivatedAt
	}
	if in.Status == domain.ProvisioningActive && p.ActivatedAt == nil {
		now := time.Now().UTC()
		p.ActivatedAt = &now
		// Reflect the isolated deployment on the venue record.
		if v, verr := s.venues.GetByID(ctx, venueID); verr == nil {
			v.Deployment = domain.DeploymentDedicated
			_ = s.venues.Update(ctx, v)
		}
	}
	if err := s.provisioning.Upsert(ctx, p); err != nil {
		return nil, err
	}
	return s.provisioning.Get(ctx, venueID)
}

// GetProvisioning returns a venue's dedicated-instance state (none if unset).
func (s *SubscriptionService) GetProvisioning(ctx context.Context, venueID uuid.UUID) (*domain.Provisioning, error) {
	p, err := s.provisioning.Get(ctx, venueID)
	if err == domain.ErrNotFound {
		return &domain.Provisioning{VenueID: venueID, Status: domain.ProvisioningNone}, nil
	}
	return p, err
}

// --- venue-owner surface ---

// FeatureStatus is one row of the owner's entitlement view: what the feature is,
// whether the plan entitles the venue to it, and whether the owner has it on.
type FeatureStatus struct {
	domain.FeatureDef
	Entitled bool `json:"entitled"`
	Enabled  bool `json:"enabled"`
	Locked   bool `json:"locked"`
}

// OwnerEntitlements is what the venue owner sees: their plan, every feature with
// its entitled/enabled/locked state, and the quotas.
type OwnerEntitlements struct {
	Entitlements domain.Entitlements `json:"entitlements"`
	// Subscription holds the billing cycle, period dates and any scheduled
	// change. Nil when the venue has no plan.
	Subscription *domain.Subscription `json:"subscription"`
	Features     []FeatureStatus      `json:"features"`
}

// OwnerView builds the owner-facing entitlement view, merging the plan ceiling
// with the owner's per-feature module toggles. Locked features (not in the plan)
// are shown too, so the frontend can present an upsell.
func (s *SubscriptionService) OwnerView(ctx context.Context, venueID uuid.UUID) (*OwnerEntitlements, error) {
	ent, err := s.resolver.Resolve(ctx, venueID)
	if err != nil {
		return nil, err
	}
	venue, err := s.venues.GetByID(ctx, venueID)
	if err != nil {
		return nil, err
	}
	sub, err := s.billing.subscription(ctx, venueID)
	if err != nil {
		return nil, err
	}
	out := &OwnerEntitlements{Entitlements: ent, Subscription: sub, Features: []FeatureStatus{}}
	for _, def := range domain.FeatureCatalog {
		entitled := ent.Allows(def.Key)
		fs := FeatureStatus{FeatureDef: def, Entitled: entitled, Locked: !entitled}
		switch {
		case def.Kind == domain.FeatureCore:
			fs.Enabled = true
		case def.OwnerToggle:
			fs.Enabled = domain.FeatureOn(ent, *venue, def.Key)
		default:
			// Platform-only (e.g. dedicated instance): enabled tracks entitlement.
			fs.Enabled = entitled
		}
		out.Features = append(out.Features, fs)
	}
	return out, nil
}

// ToggleModule switches an optional, owner-toggleable feature on or off for the
// venue. It refuses to turn on a feature the plan does not include (upgrade
// required) and refuses features that are core or platform-only.
func (s *SubscriptionService) ToggleModule(ctx context.Context, venueID uuid.UUID, feature domain.Feature, on bool) (*OwnerEntitlements, error) {
	def, ok := domain.FeatureByKey(feature)
	if !ok || def.Kind == domain.FeatureCore || !def.OwnerToggle {
		return nil, fmt.Errorf("%w: %q is not an owner-toggleable feature", domain.ErrInvalidInput, feature)
	}
	ent, err := s.resolver.Resolve(ctx, venueID)
	if err != nil {
		return nil, err
	}
	if on && !ent.Allows(feature) {
		return nil, fmt.Errorf("%w: %q is not in the current plan", domain.ErrUpgradeRequired, feature)
	}
	venue, err := s.venues.GetByID(ctx, venueID)
	if err != nil {
		return nil, err
	}
	// Features can build on each other: the base goes on first and off last.
	if on {
		if missing := domain.MissingRequirements(ent, *venue, feature); len(missing) > 0 {
			return nil, fmt.Errorf("%w: %s needs %s. Turn that on first",
				domain.ErrInvalidInput, def.Name, missing[0].Name)
		}
	} else if using := domain.DependentsOn(ent, *venue, feature); len(using) > 0 {
		return nil, fmt.Errorf("%w: %s uses %s. Turn off %s first",
			domain.ErrInvalidInput, using[0].Name, def.Name, using[0].Name)
	}
	m, _ := feature.Module()
	if venue.Modules == nil {
		venue.Modules = map[domain.Module]bool{}
	}
	venue.Modules[m] = on
	if err := s.venues.Update(ctx, venue); err != nil {
		return nil, err
	}
	return s.OwnerView(ctx, venueID)
}

func removeFeature(list []domain.Feature, f domain.Feature) []domain.Feature {
	out := make([]domain.Feature, 0, len(list))
	for _, x := range list {
		if x != f {
			out = append(out, x)
		}
	}
	return out
}
