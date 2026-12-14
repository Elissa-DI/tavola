package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// PlanService is the platform-admin surface for the package catalog: it manages
// packages and, one feature at a time, which optional features each package
// contains. Every mutation invalidates the entitlement resolver so a change
// takes effect immediately. Core features are implicit and can never be added,
// removed or moved.
type PlanService struct {
	packages repository.PackageRepository
	subs     repository.SubscriptionRepository
	resolver *EntitlementResolver
	tx       repository.Tx
}

// NewPlanService constructs a PlanService.
func NewPlanService(
	packages repository.PackageRepository,
	subs repository.SubscriptionRepository,
	resolver *EntitlementResolver,
	tx repository.Tx,
) *PlanService {
	return &PlanService{packages: packages, subs: subs, resolver: resolver, tx: tx}
}

// Catalog returns the master feature catalog the admin toggles into packages.
func (s *PlanService) Catalog() []domain.FeatureDef { return domain.FeatureCatalog }

// ListPackages returns every package with its optional features and quotas.
func (s *PlanService) ListPackages(ctx context.Context) ([]domain.Package, error) {
	return s.packages.List(ctx)
}

// GetPackage returns one package by id.
func (s *PlanService) GetPackage(ctx context.Context, id uuid.UUID) (*domain.Package, error) {
	return s.packages.GetByID(ctx, id)
}

// CreatePackageInput describes a new package.
type CreatePackageInput struct {
	Key          string
	Name         string
	Description  string
	TierRank     int
	MonthlyCents int64
	AnnualCents  int64
	IsDefault    bool
	Active       bool
	Quotas       map[string]int
	Features     []domain.Feature
}

// CreatePackage creates a package and seeds its optional features atomically.
func (s *PlanService) CreatePackage(ctx context.Context, in CreatePackageInput) (*domain.Package, error) {
	key := strings.ToLower(strings.TrimSpace(in.Key))
	if key == "" || strings.TrimSpace(in.Name) == "" {
		return nil, fmt.Errorf("%w: key and name are required", domain.ErrInvalidInput)
	}
	for _, f := range in.Features {
		if !domain.IsOptionalFeature(f) {
			return nil, fmt.Errorf("%w: %q is not a sellable optional feature", domain.ErrInvalidInput, f)
		}
	}
	now := time.Now().UTC()
	pkg := &domain.Package{
		BaseEntity:   domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		Key:          key,
		Name:         strings.TrimSpace(in.Name),
		Description:  in.Description,
		TierRank:     in.TierRank,
		MonthlyCents: in.MonthlyCents,
		AnnualCents:  in.AnnualCents,
		IsDefault:    in.IsDefault,
		Active:       in.Active,
		Quotas:       in.Quotas,
	}
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.packages.Create(ctx, pkg); err != nil {
			return err
		}
		for _, f := range dedupeFeatures(in.Features) {
			if err := s.packages.AddFeature(ctx, pkg.ID, f); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.resolver.Invalidate()
	return s.packages.GetByID(ctx, pkg.ID)
}

// UpdatePackageInput carries the editable package fields (not its features).
type UpdatePackageInput struct {
	Name         string
	Description  string
	TierRank     int
	MonthlyCents int64
	AnnualCents  int64
	IsDefault    bool
	Active       bool
	Quotas       map[string]int
}

// UpdatePackage edits a package's metadata, pricing, quotas and active flag.
func (s *PlanService) UpdatePackage(ctx context.Context, id uuid.UUID, in UpdatePackageInput) (*domain.Package, error) {
	pkg, err := s.packages.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, fmt.Errorf("%w: name is required", domain.ErrInvalidInput)
	}
	pkg.Name = strings.TrimSpace(in.Name)
	pkg.Description = in.Description
	pkg.TierRank = in.TierRank
	pkg.MonthlyCents = in.MonthlyCents
	pkg.AnnualCents = in.AnnualCents
	pkg.IsDefault = in.IsDefault
	pkg.Active = in.Active
	pkg.Quotas = in.Quotas
	if err := s.packages.Update(ctx, pkg); err != nil {
		return nil, err
	}
	s.resolver.Invalidate()
	return s.packages.GetByID(ctx, id)
}

// DeletePackage soft-deletes a package. It refuses while any venue is still
// subscribed — the admin must move those venues to another package first.
func (s *PlanService) DeletePackage(ctx context.Context, id uuid.UUID) error {
	n, err := s.subs.CountByPackage(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: %d venue(s) still subscribed to this package", domain.ErrConflict, n)
	}
	if err := s.packages.SoftDelete(ctx, id); err != nil {
		return err
	}
	s.resolver.Invalidate()
	return nil
}

// AddFeature toggles one optional feature into a package.
func (s *PlanService) AddFeature(ctx context.Context, packageID uuid.UUID, feature domain.Feature) (*domain.Package, error) {
	if !domain.IsOptionalFeature(feature) {
		return nil, fmt.Errorf("%w: %q is not a sellable optional feature", domain.ErrInvalidInput, feature)
	}
	if _, err := s.packages.GetByID(ctx, packageID); err != nil {
		return nil, err
	}
	if err := s.packages.AddFeature(ctx, packageID, feature); err != nil {
		return nil, err
	}
	s.resolver.Invalidate()
	return s.packages.GetByID(ctx, packageID)
}

// RemoveFeature toggles one optional feature out of a package.
func (s *PlanService) RemoveFeature(ctx context.Context, packageID uuid.UUID, feature domain.Feature) (*domain.Package, error) {
	if _, err := s.packages.GetByID(ctx, packageID); err != nil {
		return nil, err
	}
	if err := s.packages.RemoveFeature(ctx, packageID, feature); err != nil {
		return nil, err
	}
	s.resolver.Invalidate()
	return s.packages.GetByID(ctx, packageID)
}

// MoveFeature moves one optional feature from one package to another in a single
// transaction: the admin's "Move to…" control.
func (s *PlanService) MoveFeature(ctx context.Context, feature domain.Feature, fromID, toID uuid.UUID) error {
	if !domain.IsOptionalFeature(feature) {
		return fmt.Errorf("%w: %q is not a sellable optional feature", domain.ErrInvalidInput, feature)
	}
	if fromID == toID {
		return fmt.Errorf("%w: source and target packages are the same", domain.ErrInvalidInput)
	}
	if _, err := s.packages.GetByID(ctx, fromID); err != nil {
		return err
	}
	if _, err := s.packages.GetByID(ctx, toID); err != nil {
		return err
	}
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.packages.RemoveFeature(ctx, fromID, feature); err != nil {
			return err
		}
		return s.packages.AddFeature(ctx, toID, feature)
	})
	if err != nil {
		return err
	}
	s.resolver.Invalidate()
	return nil
}

func dedupeFeatures(in []domain.Feature) []domain.Feature {
	seen := map[domain.Feature]struct{}{}
	out := []domain.Feature{}
	for _, f := range in {
		if _, ok := seen[f]; ok {
			continue
		}
		seen[f] = struct{}{}
		out = append(out, f)
	}
	return out
}
