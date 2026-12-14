package domain

import (
	"time"

	"github.com/google/uuid"
)

// Feature is a stable key for a sellable capability. Packages bundle features
// and a venue's subscription decides which it may use. The optional feature
// keys deliberately share their string value with the matching Module constant,
// so the package ceiling (what a venue MAY turn on) and the owner toggle (what
// the owner HAS turned on) line up without a translation table.
type Feature string

const (
	// Core features ship in every package and can never be removed from one.
	FeatureMenu     Feature = "menu"
	FeatureTables   Feature = "tables"
	FeatureOrders   Feature = "orders"
	FeatureInvoices Feature = "invoices"

	// Optional features a platform admin assembles into packages.
	FeatureLoyalty       Feature = "loyalty"
	FeatureFreeAppetizer Feature = "free_appetizer"
	FeatureAIAssistant   Feature = "ai_assistant"
	FeatureReviews       Feature = "reviews"
	FeatureStaff         Feature = "staff"
	FeatureRemoteOrder   Feature = "remote_order"
	FeatureReservations  Feature = "reservations"
	// FeatureDedicated is sold in the top package and gates eligibility for an
	// isolated (dedicated) deployment. It is platform-provisioned, so the owner
	// cannot toggle it.
	FeatureDedicated Feature = "dedicated_instance"
)

// FeatureKind separates always-on core from sellable optional features.
type FeatureKind string

const (
	FeatureCore     FeatureKind = "core"
	FeatureOptional FeatureKind = "optional"
)

// FeatureDef is one entry in the master catalog the admin toggles into packages.
type FeatureDef struct {
	Key         Feature     `json:"key"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Category    string      `json:"category"`
	Kind        FeatureKind `json:"kind"`
	// OwnerToggle reports whether the venue owner can switch the feature on/off
	// once entitled (it maps to a venue Module). Platform-only features are false.
	OwnerToggle bool `json:"owner_toggle"`
}

// FeatureCatalog is the master inventory of everything that can be sold. It is
// the source of truth for the admin's feature × package matrix; packages only
// ever reference keys from here. Ordered for stable display.
var FeatureCatalog = []FeatureDef{
	{FeatureMenu, "Menu", "Structured menu with QR surface", "core", FeatureCore, false},
	{FeatureTables, "Tables & spaces", "Bookable tables and rooms", "core", FeatureCore, false},
	{FeatureOrders, "Orders & dispatch", "Orders, station tickets and waiter dispatch", "core", FeatureCore, false},
	{FeatureInvoices, "Invoices & payments", "Bills, split payments, refunds and receipts", "core", FeatureCore, false},

	{FeatureReviews, "Reviews", "Post-visit guest reviews and responses", "engagement", FeatureOptional, true},
	{FeatureStaff, "Staff management", "Staff accounts, roles and scheduling", "operations", FeatureOptional, true},
	{FeatureLoyalty, "Loyalty & guest lifecycle", "Points, stamps, tiers, promotions and journeys", "engagement", FeatureOptional, true},
	{FeatureFreeAppetizer, "First-visit treat", "First-visit free-appetizer offer and codes", "engagement", FeatureOptional, true},
	{FeatureRemoteOrder, "Remote ordering", "Ahead-of-time ordering with an ETA", "operations", FeatureOptional, true},
	{FeatureReservations, "Reservations", "Table and room reservations", "operations", FeatureOptional, true},
	{FeatureAIAssistant, "AI assistant", "Grounded menu chat and suggestions", "ai", FeatureOptional, true},
	{FeatureDedicated, "Dedicated instance", "Eligibility for an isolated deployment", "infrastructure", FeatureOptional, false},
}

// FeatureByKey returns the catalog entry for a key.
func FeatureByKey(k Feature) (FeatureDef, bool) {
	for _, d := range FeatureCatalog {
		if d.Key == k {
			return d, true
		}
	}
	return FeatureDef{}, false
}

// IsCoreFeature reports whether a feature is always-on core.
func IsCoreFeature(k Feature) bool {
	d, ok := FeatureByKey(k)
	return ok && d.Kind == FeatureCore
}

// IsOptionalFeature reports whether a feature exists and is sellable (optional).
func IsOptionalFeature(k Feature) bool {
	d, ok := FeatureByKey(k)
	return ok && d.Kind == FeatureOptional
}

// CoreFeatures returns every always-on feature.
func CoreFeatures() []Feature {
	out := []Feature{}
	for _, d := range FeatureCatalog {
		if d.Kind == FeatureCore {
			out = append(out, d.Key)
		}
	}
	return out
}

// Module returns the owner-toggle Module matching an optional feature. The
// optional feature keys and Module values share their string, so this is a
// direct view; ok is false for core and platform-only features.
func (f Feature) Module() (Module, bool) {
	d, ok := FeatureByKey(f)
	if !ok || !d.OwnerToggle {
		return "", false
	}
	return Module(f), true
}

// Package is a named bundle of optional features plus usage quotas that a venue
// subscribes to. Core features are implicit in every package and are never
// stored as rows. Features is populated on read from the package_features join.
type Package struct {
	BaseEntity
	Key          string         `json:"key"`
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	TierRank     int            `json:"tier_rank"`
	MonthlyCents int64          `json:"monthly_cents"`
	AnnualCents  int64          `json:"annual_cents"`
	IsDefault    bool           `json:"is_default"`
	Active       bool           `json:"active"`
	Quotas       map[string]int `json:"quotas"`
	Features     []Feature      `json:"features"`
}

// Quota returns the package's limit for key. limited is false when the quota is
// absent, which means unlimited.
func (p Package) Quota(key string) (limit int, limited bool) {
	if p.Quotas == nil {
		return 0, false
	}
	v, ok := p.Quotas[key]
	if !ok || v < 0 {
		return 0, false
	}
	return v, true
}

// SubscriptionState is the lifecycle state of a venue's subscription.
type SubscriptionState string

const (
	SubTrialing SubscriptionState = "trialing"
	SubActive   SubscriptionState = "active"
	SubPastDue  SubscriptionState = "past_due"
	SubCanceled SubscriptionState = "canceled"
)

// ValidSubscriptionState reports whether s is a known state.
func ValidSubscriptionState(s SubscriptionState) bool {
	switch s {
	case SubTrialing, SubActive, SubPastDue, SubCanceled:
		return true
	}
	return false
}

// BillingCycle is how often a subscription renews.
type BillingCycle string

const (
	BillingMonthly BillingCycle = "monthly"
	BillingAnnual  BillingCycle = "annual"
)

// ValidBillingCycle reports whether c is a known cycle.
func ValidBillingCycle(c BillingCycle) bool {
	return c == BillingMonthly || c == BillingAnnual
}

// Subscription links one venue to one package, with state, billing cycle, and a
// per-venue override layer (Grants/Revokes) the admin uses for one-off deals and
// grandfathering without distorting the shared package.
type Subscription struct {
	BaseEntity
	VenueID          uuid.UUID         `json:"venue_id"`
	PackageID        uuid.UUID         `json:"package_id"`
	PackageKey       string            `json:"package_key"`
	State            SubscriptionState `json:"state"`
	BillingCycle     BillingCycle      `json:"billing_cycle"`
	TrialEndsAt      *time.Time        `json:"trial_ends_at,omitempty"`
	CurrentPeriodEnd *time.Time        `json:"current_period_end,omitempty"`
	GraceUntil       *time.Time        `json:"grace_until,omitempty"`
	CanceledAt       *time.Time        `json:"canceled_at,omitempty"`
	Provider         string            `json:"provider"`
	ProviderRef      string            `json:"provider_ref,omitempty"`
	Grants           []Feature         `json:"grants"`
	Revokes          []Feature         `json:"revokes"`
}

// OptionalFeaturesActive reports whether the package's optional features apply
// right now. trialing/active always apply; past_due applies until the grace
// window lapses; canceled never applies (core stays, enforced elsewhere).
func (s Subscription) OptionalFeaturesActive(now time.Time) bool {
	switch s.State {
	case SubActive, SubTrialing:
		return true
	case SubPastDue:
		return s.GraceUntil != nil && now.Before(*s.GraceUntil)
	default:
		return false
	}
}

// Entitlements is the resolved, authoritative view of what a venue may use right
// now: the ceiling of features (already accounting for subscription state,
// grants and revokes) plus the package's quotas. Services and the RequireFeature
// middleware resolve against this; the client never decides it.
type Entitlements struct {
	VenueID     uuid.UUID         `json:"venue_id"`
	PackageKey  string            `json:"package_key"`
	PackageName string            `json:"package_name"`
	State       SubscriptionState `json:"state"`
	Active      bool              `json:"active"`
	Features    map[Feature]bool  `json:"features"`
	Quotas      map[string]int    `json:"quotas"`
}

// Allows reports whether the venue is entitled to a feature (the plan ceiling).
func (e Entitlements) Allows(f Feature) bool { return e.Features[f] }

// Quota returns the entitled limit for key; limited is false when unlimited.
func (e Entitlements) Quota(key string) (limit int, limited bool) {
	if e.Quotas == nil {
		return 0, false
	}
	v, ok := e.Quotas[key]
	if !ok || v < 0 {
		return 0, false
	}
	return v, true
}

// ResolveEntitlements computes the authoritative feature ceiling for a venue.
// It is pure (no I/O) so it is unit-testable: core features are always granted;
// when the subscription's optional features are active the package features and
// admin grants are added and admin revokes removed (never core). A venue with no
// subscription, or past its grace window, keeps core features only.
func ResolveEntitlements(venueID uuid.UUID, pkg *Package, sub *Subscription, now time.Time) Entitlements {
	feats := map[Feature]bool{}
	for _, f := range CoreFeatures() {
		feats[f] = true
	}
	e := Entitlements{VenueID: venueID, Features: feats, Quotas: map[string]int{}}
	if pkg == nil || sub == nil {
		e.State = SubCanceled
		return e
	}
	e.PackageKey = pkg.Key
	e.PackageName = pkg.Name
	e.State = sub.State
	if pkg.Quotas != nil {
		e.Quotas = pkg.Quotas
	}
	e.Active = sub.OptionalFeaturesActive(now)
	if !e.Active {
		return e
	}
	for _, f := range pkg.Features {
		feats[f] = true
	}
	for _, f := range sub.Grants {
		feats[f] = true
	}
	for _, f := range sub.Revokes {
		if !IsCoreFeature(f) {
			feats[f] = false
		}
	}
	return e
}

// ProvisioningStatus tracks the lifecycle of a dedicated (isolated) deployment.
// V1 records the state only; the infra automation that acts on it is deferred.
type ProvisioningStatus string

const (
	ProvisioningNone       ProvisioningStatus = "none"
	ProvisioningRequested  ProvisioningStatus = "requested"
	ProvisioningInProgress ProvisioningStatus = "in_progress"
	ProvisioningActive     ProvisioningStatus = "active"
	ProvisioningFailed     ProvisioningStatus = "failed"
)

// ValidProvisioningStatus reports whether s is a known status.
func ValidProvisioningStatus(s ProvisioningStatus) bool {
	switch s {
	case ProvisioningNone, ProvisioningRequested, ProvisioningInProgress, ProvisioningActive, ProvisioningFailed:
		return true
	}
	return false
}

// Provisioning is the control-plane record for a venue's dedicated instance.
type Provisioning struct {
	VenueID     uuid.UUID          `json:"venue_id"`
	Status      ProvisioningStatus `json:"status"`
	Notes       string             `json:"notes,omitempty"`
	RequestedAt *time.Time         `json:"requested_at,omitempty"`
	ActivatedAt *time.Time         `json:"activated_at,omitempty"`
	UpdatedAt   time.Time          `json:"updated_at"`
}

// PackageSeed is a default package definition seeded at startup if absent.
type PackageSeed struct {
	Key          string
	Name         string
	Description  string
	TierRank     int
	MonthlyCents int64
	AnnualCents  int64
	IsDefault    bool
	Quotas       map[string]int
	Features     []Feature
}

// DefaultPackages are the three starter bundles seeded on first run. They are a
// starting point only: a platform admin re-assembles features and quotas freely,
// and the seeder never overwrites a package that already exists.
var DefaultPackages = []PackageSeed{
	{
		Key: "starter", Name: "Starter",
		Description:  "The floor essentials for a single venue.",
		TierRank:     1,
		MonthlyCents: 4900, AnnualCents: 49000,
		IsDefault: true,
		Quotas:    map[string]int{"stations": 2, "staff": 5, "ai_messages_month": 0},
		Features:  []Feature{FeatureReviews, FeatureStaff},
	},
	{
		Key: "pro", Name: "Pro",
		Description:  "Engagement and ahead-of-time service for growing venues.",
		TierRank:     2,
		MonthlyCents: 9900, AnnualCents: 99000,
		Quotas:   map[string]int{"stations": 6, "staff": 25, "ai_messages_month": 0},
		Features: []Feature{FeatureReviews, FeatureStaff, FeatureLoyalty, FeatureFreeAppetizer, FeatureRemoteOrder, FeatureReservations},
	},
	{
		Key: "ultimate", Name: "Ultimate",
		Description:  "Everything, including the AI assistant and a dedicated instance.",
		TierRank:     3,
		MonthlyCents: 19900, AnnualCents: 199000,
		Quotas: map[string]int{}, // unlimited
		Features: []Feature{
			FeatureReviews, FeatureStaff, FeatureLoyalty, FeatureFreeAppetizer,
			FeatureRemoteOrder, FeatureReservations, FeatureAIAssistant, FeatureDedicated,
		},
	},
}
