// Package seed holds idempotent seeders run at startup.
package seed

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// Permissions upserts the full permission catalog. Idempotent: safe to run at
// every startup.
func Permissions(ctx context.Context, repo repository.PermissionRepository) error {
	for code, desc := range domain.PermissionCatalog {
		if err := repo.Upsert(ctx, domain.Permission{Code: code, Description: desc}); err != nil {
			return err
		}
	}
	log.Info().Int("count", len(domain.PermissionCatalog)).Msg("permission catalog seeded")
	return nil
}

// Packages seeds the default Starter/Pro/Ultimate packages and their features if
// absent. Idempotent and non-destructive: a package whose key already exists is
// left untouched, so a platform admin's edits to the defaults always survive a
// restart. New packages the admin creates are never affected.
func Packages(ctx context.Context, repo repository.PackageRepository) error {
	created := 0
	for _, def := range domain.DefaultPackages {
		if _, err := repo.GetByKey(ctx, def.Key); err == nil {
			continue // already present — do not overwrite
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		now := time.Now().UTC()
		pkg := &domain.Package{
			BaseEntity:   domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
			Key:          def.Key,
			Name:         def.Name,
			Description:  def.Description,
			TierRank:     def.TierRank,
			MonthlyCents: def.MonthlyCents,
			AnnualCents:  def.AnnualCents,
			IsDefault:    def.IsDefault,
			Active:       true,
			Quotas:       def.Quotas,
		}
		if err := repo.Create(ctx, pkg); err != nil {
			return err
		}
		for _, f := range def.Features {
			if err := repo.AddFeature(ctx, pkg.ID, f); err != nil {
				return err
			}
		}
		created++
	}
	if created > 0 {
		log.Info().Int("created", created).Msg("default packages seeded")
	}
	return nil
}
