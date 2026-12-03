// Package postgres contains the concrete, SQL-backed implementations of the
// repository interfaces, plus connection pooling and migration plumbing.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/config"
)

// Connect builds a tuned pgx connection pool, retrying the initial connection
// (containers boot slowly) and verifying it with Ping.
func Connect(ctx context.Context, cfg config.DBConfig) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.DSN())
	if err != nil {
		return nil, fmt.Errorf("parse db config: %w", err)
	}
	poolCfg.MaxConns = cfg.MaxConns
	poolCfg.MinConns = cfg.MinConns
	poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime
	poolCfg.HealthCheckPeriod = cfg.HealthCheck

	const maxAttempts = 10
	var pool *pgxpool.Pool
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		pool, err = pgxpool.NewWithConfig(ctx, poolCfg)
		if err == nil {
			pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = pool.Ping(pingCtx)
			cancel()
			if err == nil {
				log.Info().Str("db", cfg.Name).Msg("connected to postgres")
				return pool, nil
			}
			pool.Close()
		}
		wait := time.Duration(attempt) * time.Second
		log.Warn().Err(err).Int("attempt", attempt).Dur("retry_in", wait).
			Str("db", maskDSN(cfg)).Msg("postgres connect failed, retrying")
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	return nil, fmt.Errorf("could not connect to postgres after %d attempts: %w", maxAttempts, err)
}

// maskDSN returns a log-safe description of the DB target without the password.
func maskDSN(cfg config.DBConfig) string {
	return fmt.Sprintf("postgres://%s:****@%s:%s/%s", cfg.User, cfg.Host, cfg.Port, cfg.Name)
}
