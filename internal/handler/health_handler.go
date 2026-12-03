package handler

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/Elissa-DI/tavola/pkg/response"
)

// HealthHandler reports service liveness and dependency readiness.
type HealthHandler struct {
	db  *pgxpool.Pool // may be nil when DB is disabled
	rdb *redis.Client // may be nil when Redis is disabled
}

// NewHealthHandler constructs the health handler. db and rdb may be nil.
func NewHealthHandler(db *pgxpool.Pool, rdb *redis.Client) *HealthHandler {
	return &HealthHandler{db: db, rdb: rdb}
}

// Check godoc
// @Summary      Health check
// @Description  Liveness probe plus readiness of optional dependencies.
// @Tags         health
// @Produce      json
// @Success      200  {object}  response.Response
// @Router       /health [get]
func (h *HealthHandler) Check(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	deps := gin.H{
		"database": depStatus(h.db == nil, func() error { return h.db.Ping(ctx) }),
		"redis":    depStatus(h.rdb == nil, func() error { return h.rdb.Ping(ctx).Err() }),
	}

	response.OK(c, gin.H{
		"status": "ok",
		"time":   time.Now().UTC(),
		"deps":   deps,
	})
}

// depStatus returns "disabled", "ok", or "down" for an optional dependency.
func depStatus(disabled bool, ping func() error) string {
	if disabled {
		return "disabled"
	}
	if err := ping(); err != nil {
		return "down"
	}
	return "ok"
}
