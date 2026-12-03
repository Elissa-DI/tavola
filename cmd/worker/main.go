// Command worker is the background processor entrypoint. It shares config, DB,
// and migrations with the API and runs long-lived processors (e.g. a
// transactional outbox dispatcher, reminder/notification schedulers, search
// indexers) under a context cancelled on SIGINT/SIGTERM.
package main

import (
	"context"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/repository/postgres"
	"github.com/Elissa-DI/tavola/pkg/logger"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}
	logger.Init(cfg.App.Env)
	log.Info().Str("app", cfg.App.Name).Msg("starting worker")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var db *pgxpool.Pool
	if cfg.DB.Enabled {
		db, err = postgres.Connect(ctx, cfg.DB)
		if err != nil {
			log.Fatal().Err(err).Msg("database connect failed")
		}
		defer db.Close()
	} else {
		log.Warn().Msg("DB_ENABLED=false — worker idle without a database")
	}

	// Example loop skeleton. Replace the tick body with real processors:
	//   - outbox dispatcher (read pending events, publish, mark sent)
	//   - loyalty/birthday reminder scheduler
	//   - appetizer-code expiry sweeper
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Info().Msg("worker shutting down")
			return
		case <-ticker.C:
			// TODO: run processors here, honoring ctx for cancellation.
			log.Debug().Msg("worker tick")
		}
	}
}
