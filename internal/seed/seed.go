// Package seed holds idempotent seeders run at startup.
package seed

import (
	"context"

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
