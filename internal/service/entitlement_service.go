package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// EntitlementResolver is the single authoritative resolver of what a venue may
// use. It reads the venue's subscription and package server-side (never from the
// client) and reduces them to a domain.Entitlements ceiling. Results are cached
// in-process with a short TTL; any package or subscription change calls
// Invalidate, which bumps a generation counter so every cached entry is ignored.
// This is the one code path the RequireFeature middleware and the services gate
// against, so entitlement decisions stay consistent and fail closed.
type EntitlementResolver struct {
	packages repository.PackageRepository
	subs     repository.SubscriptionRepository

	ttl   time.Duration
	gen   atomic.Uint64
	mu    sync.RWMutex
	cache map[uuid.UUID]entCacheEntry
}

type entCacheEntry struct {
	ent domain.Entitlements
	gen uint64
	exp time.Time
}

// NewEntitlementResolver constructs a resolver with a 60s cache TTL.
func NewEntitlementResolver(packages repository.PackageRepository, subs repository.SubscriptionRepository) *EntitlementResolver {
	return &EntitlementResolver{
		packages: packages,
		subs:     subs,
		ttl:      60 * time.Second,
		cache:    make(map[uuid.UUID]entCacheEntry),
	}
}

// Resolve returns the venue's current entitlements, from cache when fresh.
func (r *EntitlementResolver) Resolve(ctx context.Context, venueID uuid.UUID) (domain.Entitlements, error) {
	gen := r.gen.Load()
	r.mu.RLock()
	e, ok := r.cache[venueID]
	r.mu.RUnlock()
	if ok && e.gen == gen && time.Now().Before(e.exp) {
		return e.ent, nil
	}
	ent, err := r.compute(ctx, venueID)
	if err != nil {
		return domain.Entitlements{}, err
	}
	r.mu.Lock()
	r.cache[venueID] = entCacheEntry{ent: ent, gen: gen, exp: time.Now().Add(r.ttl)}
	r.mu.Unlock()
	return ent, nil
}

func (r *EntitlementResolver) compute(ctx context.Context, venueID uuid.UUID) (domain.Entitlements, error) {
	sub, err := r.subs.GetByVenue(ctx, venueID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			// No subscription on file → core features only.
			return domain.ResolveEntitlements(venueID, nil, nil, time.Now()), nil
		}
		return domain.Entitlements{}, err
	}
	pkg, err := r.packages.GetByID(ctx, sub.PackageID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ResolveEntitlements(venueID, nil, nil, time.Now()), nil
		}
		return domain.Entitlements{}, err
	}
	return domain.ResolveEntitlements(venueID, pkg, sub, time.Now()), nil
}

// Invalidate discards every cached entitlement. Called after any package or
// subscription mutation so a change takes effect at once.
func (r *EntitlementResolver) Invalidate() { r.gen.Add(1) }
