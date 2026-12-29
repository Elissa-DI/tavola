package middleware

import (
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
)

// Deps are the runtime dependencies the middleware stack wires in. Any field
// may be nil; the stack degrades accordingly.
type Deps struct {
	Redis            *redis.Client
	Audit            AuditRecorder
	Sessions         SessionStore
	PlatformSessions PlatformSessionStore
	Entitlements     FeatureResolver
}

// Preset applies a tuned global middleware stack and returns a SessionManager
// for secure route groups to use with EnhancedAuth.
type Preset func(r *gin.Engine, cfg *config.Config, deps Deps) *SessionManager

// applyBase wires the always-on P0 stack in the correct outer→inner order.
func applyBase(r *gin.Engine, cfg *config.Config) {
	r.Use(Recovery()) // must be outermost
	r.Use(BodySizeLimit(cfg.Server.BodyLimit, BodyLimitException{
		Route: "/api/v1/uploads/images",
		// Room for the multipart envelope, and for slightly oversized files to
		// reach the handler and get its precise answer.
		Limit:   domain.MaxImageBytes + 1<<20,
		Message: "the image is larger than 5 MB",
	}))
	r.Use(SecurityHeaders())
	r.Use(Logger())
	r.Use(CORS(cfg))
}

// DevelopmentPreset: P0 + audit, no heavy inspection. Redis optional.
func DevelopmentPreset(r *gin.Engine, cfg *config.Config, deps Deps) *SessionManager {
	applyBase(r, cfg)
	r.Use(AuditLogger(deps.Audit))
	return NewSessionManager(deps.Sessions, cfg)
}

// ProductionPreset: full stack including SQLi scanning and audit.
func ProductionPreset(r *gin.Engine, cfg *config.Config, deps Deps) *SessionManager {
	applyBase(r, cfg)
	r.Use(SQLInjection(cfg))
	r.Use(AuditLogger(deps.Audit))
	return NewSessionManager(deps.Sessions, cfg)
}

// MinimalPreset: P0 only. For tests and lightweight deployments.
func MinimalPreset(r *gin.Engine, cfg *config.Config, deps Deps) *SessionManager {
	applyBase(r, cfg)
	return NewSessionManager(deps.Sessions, cfg)
}

// SelectPreset chooses a preset by environment name.
func SelectPreset(env string) Preset {
	switch env {
	case config.EnvProduction, config.EnvStaging:
		return ProductionPreset
	default:
		return DevelopmentPreset
	}
}

// --- route-group helpers ---

// SecureGroup attaches full authentication (JWT + session revocation).
func SecureGroup(g *gin.RouterGroup, cfg *config.Config, sm *SessionManager) {
	g.Use(EnhancedAuth(cfg, sm))
}

// ReadOptimizedGroup attaches plain JWT auth (no session round-trip) for
// read-heavy endpoints where revocation latency is acceptable.
func ReadOptimizedGroup(g *gin.RouterGroup, cfg *config.Config) {
	g.Use(Auth(cfg))
}
