// Command api is the HTTP API entrypoint and composition root: it loads config,
// wires every dependency by hand, and starts the server with graceful shutdown.
//
//	@title			Tavola API
//	@version		0.1.0
//	@description	Modular, multi-tenant hospitality platform API.
//	@BasePath		/api/v1
package main

import (
	"context"
	"os/signal"
	"syscall"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/handler"
	"github.com/Elissa-DI/tavola/internal/repository/postgres"
	"github.com/Elissa-DI/tavola/internal/server"
	"github.com/Elissa-DI/tavola/pkg/logger"
	rediswrap "github.com/Elissa-DI/tavola/pkg/redis"
)

func main() {
	// 1. Config.
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	// 2. Logging.
	logger.Init(cfg.App.Env)
	log.Info().Str("app", cfg.App.Name).Str("env", cfg.App.Env).Msg("starting api")

	// Root context cancelled on SIGINT/SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 3. Database (feature-flagged; API still boots for /health when disabled).
	var db *pgxpool.Pool
	if cfg.DB.Enabled {
		db, err = postgres.Connect(ctx, cfg.DB)
		if err != nil {
			log.Fatal().Err(err).Msg("database connect failed")
		}
		defer db.Close()
		if err := postgres.Migrate(cfg.DB); err != nil {
			log.Fatal().Err(err).Msg("migrations failed")
		}
	} else {
		log.Warn().Msg("DB_ENABLED=false — running without a database")
	}

	// 4. Redis (feature-flagged; dependent middleware degrades gracefully).
	var rdb *redis.Client
	rdb, err = rediswrap.Connect(ctx, cfg.Redis)
	if err != nil {
		log.Fatal().Err(err).Msg("redis connect failed")
	}
	if rdb != nil {
		defer func() { _ = rdb.Close() }()
	} else {
		log.Warn().Msg("REDIS_ENABLED=false — rate limiting/sessions/idempotency degrade (fail-open)")
	}

	// 5. Dependency injection.
	//    repositories(db) → services(repos) → handlers(services).
	h := &handler.Handlers{
		Health: handler.NewHealthHandler(db, rdb),
	}

	// 6. Router + middleware preset.
	if cfg.App.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}
	router := gin.New()
	handler.SetupRoutes(router, h, cfg, rdb)

	// 7. Serve with graceful shutdown.
	srv := server.New(cfg, router)
	if err := srv.Start(ctx); err != nil {
		log.Fatal().Err(err).Msg("server error")
	}
	log.Info().Msg("server stopped cleanly")
}
