package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func testPackage() *Package {
	return &Package{
		Key:      "pro",
		Name:     "Pro",
		Quotas:   map[string]int{"stations": 6, "staff": 25},
		Features: []Feature{FeatureLoyalty, FeatureReviews, FeatureStaff},
	}
}

func TestResolveEntitlements_NoSubscription_CoreOnly(t *testing.T) {
	e := ResolveEntitlements(uuid.New(), nil, nil, time.Now())
	for _, f := range CoreFeatures() {
		if !e.Allows(f) {
			t.Fatalf("core feature %q should always be allowed", f)
		}
	}
	if e.Allows(FeatureLoyalty) {
		t.Fatal("no subscription must not grant optional features")
	}
	if e.Active {
		t.Fatal("no subscription must not be active")
	}
}

func TestResolveEntitlements_Active_GrantsPackageFeatures(t *testing.T) {
	sub := &Subscription{State: SubActive}
	e := ResolveEntitlements(uuid.New(), testPackage(), sub, time.Now())
	if !e.Allows(FeatureLoyalty) || !e.Allows(FeatureReviews) {
		t.Fatal("active subscription must grant package features")
	}
	if e.Allows(FeatureAIAssistant) {
		t.Fatal("a feature not in the package must not be allowed")
	}
	if !e.Allows(FeatureOrders) {
		t.Fatal("core features must still be present")
	}
	if got, ok := e.Quota("stations"); !ok || got != 6 {
		t.Fatalf("expected stations quota 6, got %d (ok=%v)", got, ok)
	}
}

func TestResolveEntitlements_Canceled_DropsOptional(t *testing.T) {
	sub := &Subscription{State: SubCanceled}
	e := ResolveEntitlements(uuid.New(), testPackage(), sub, time.Now())
	if e.Allows(FeatureLoyalty) {
		t.Fatal("canceled subscription must drop optional features")
	}
	if !e.Allows(FeatureMenu) {
		t.Fatal("canceled subscription must keep core features")
	}
}

func TestResolveEntitlements_PastDue_GraceWindow(t *testing.T) {
	now := time.Now()
	future := now.Add(time.Hour)
	past := now.Add(-time.Hour)

	within := &Subscription{State: SubPastDue, GraceUntil: &future}
	if !ResolveEntitlements(uuid.New(), testPackage(), within, now).Allows(FeatureLoyalty) {
		t.Fatal("past_due within grace must keep optional features")
	}
	expired := &Subscription{State: SubPastDue, GraceUntil: &past}
	if ResolveEntitlements(uuid.New(), testPackage(), expired, now).Allows(FeatureLoyalty) {
		t.Fatal("past_due past grace must drop optional features")
	}
	noGrace := &Subscription{State: SubPastDue}
	if ResolveEntitlements(uuid.New(), testPackage(), noGrace, now).Allows(FeatureLoyalty) {
		t.Fatal("past_due with no grace window must drop optional features")
	}
}

func TestResolveEntitlements_GrantsAndRevokes(t *testing.T) {
	sub := &Subscription{
		State:   SubActive,
		Grants:  []Feature{FeatureAIAssistant}, // one-off add not in package
		Revokes: []Feature{FeatureReviews},     // pulled from package
	}
	e := ResolveEntitlements(uuid.New(), testPackage(), sub, time.Now())
	if !e.Allows(FeatureAIAssistant) {
		t.Fatal("granted feature must be allowed")
	}
	if e.Allows(FeatureReviews) {
		t.Fatal("revoked feature must not be allowed")
	}
	if !e.Allows(FeatureLoyalty) {
		t.Fatal("a package feature not revoked must remain")
	}
}

func TestResolveEntitlements_RevokeCannotDropCore(t *testing.T) {
	sub := &Subscription{State: SubActive, Revokes: []Feature{FeatureOrders}}
	e := ResolveEntitlements(uuid.New(), testPackage(), sub, time.Now())
	if !e.Allows(FeatureOrders) {
		t.Fatal("core features must never be revocable")
	}
}

func TestFeatureCatalog_ClassificationAndToggle(t *testing.T) {
	if !IsCoreFeature(FeatureOrders) || IsOptionalFeature(FeatureOrders) {
		t.Fatal("orders must be core")
	}
	if !IsOptionalFeature(FeatureLoyalty) || IsCoreFeature(FeatureLoyalty) {
		t.Fatal("loyalty must be optional")
	}
	// Optional owner-toggle feature keys must match their Module value.
	if m, ok := FeatureLoyalty.Module(); !ok || m != ModuleLoyalty {
		t.Fatalf("loyalty feature should map to the loyalty module, got %q ok=%v", m, ok)
	}
	// Platform-only features have no owner toggle.
	if _, ok := FeatureDedicated.Module(); ok {
		t.Fatal("dedicated instance must not be owner-toggleable")
	}
	if _, ok := FeatureOrders.Module(); ok {
		t.Fatal("core features must not be owner-toggleable")
	}
}

func TestPackageQuota_UnlimitedWhenAbsentOrNegative(t *testing.T) {
	p := Package{Quotas: map[string]int{"staff": -1, "stations": 3}}
	if _, ok := p.Quota("staff"); ok {
		t.Fatal("negative quota means unlimited")
	}
	if _, ok := p.Quota("ai_messages_month"); ok {
		t.Fatal("absent quota means unlimited")
	}
	if got, ok := p.Quota("stations"); !ok || got != 3 {
		t.Fatalf("expected 3, got %d ok=%v", got, ok)
	}
}

func TestShiftsNeedStaff(t *testing.T) {
	pkg := &Package{Key: "pro", Features: []Feature{FeatureStaff, FeatureShifts}}
	on := func(mods ...Module) Venue {
		v := Venue{Modules: map[Module]bool{}}
		for _, m := range mods {
			v.Modules[m] = true
		}
		return v
	}
	full := ResolveEntitlements(uuid.New(), pkg, &Subscription{State: SubActive}, time.Now())
	if !full.Allows(FeatureShifts) || !FeatureOn(full, on(ModuleStaff, ModuleShifts), FeatureShifts) {
		t.Fatal("shifts must work when staff and shifts are in the plan and on")
	}
	if FeatureOn(full, on(ModuleShifts), FeatureShifts) {
		t.Fatal("shifts must not count while staff is switched off")
	}
	if got := MissingRequirements(full, on(), FeatureShifts); len(got) != 1 || got[0].Key != FeatureStaff {
		t.Fatalf("expected staff to be missing, got %v", got)
	}
	if got := DependentsOn(full, on(ModuleStaff, ModuleShifts), FeatureStaff); len(got) != 1 || got[0].Key != FeatureShifts {
		t.Fatalf("expected shifts to depend on staff, got %v", got)
	}
	revoked := ResolveEntitlements(uuid.New(), pkg,
		&Subscription{State: SubActive, Revokes: []Feature{FeatureStaff}}, time.Now())
	if revoked.Allows(FeatureShifts) {
		t.Fatal("losing staff from the plan must take shifts with it")
	}
}
