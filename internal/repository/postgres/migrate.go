package postgres

import (
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // register pgx driver
	_ "github.com/golang-migrate/migrate/v4/source/file"     // register file source
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/config"
)

// Migrate runs all pending up-migrations from cfg.MigrationsPath. It is safe to
// call at every startup: when there is nothing to apply it returns nil.
func Migrate(cfg config.DBConfig) error {
	sourceURL := "file://" + cfg.MigrationsPath
	// golang-migrate's pgx driver uses the "pgx5://" scheme.
	dbURL := "pgx5://" + cfg.DSN()[len("postgres://"):]

	m, err := migrate.New(sourceURL, dbURL)
	if err != nil {
		return fmt.Errorf("init migrations: %w", err)
	}
	defer func() { _, _ = m.Close() }()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply migrations: %w", err)
	}
	log.Info().Msg("migrations up to date")
	return nil
}
