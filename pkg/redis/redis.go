// Package redis wraps go-redis connection setup. Redis is feature-flagged:
// Connect returns (nil, nil) when disabled so callers can degrade gracefully.
package redis

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Elissa-DI/tavola/config"
)

// Connect dials Redis when enabled and verifies the connection with PING.
// When Redis is disabled it returns (nil, nil).
func Connect(ctx context.Context, cfg config.RedisConfig) (*redis.Client, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	client := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr(),
		Password: cfg.Password,
		DB:       cfg.DB,
	})
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}
