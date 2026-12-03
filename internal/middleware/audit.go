package middleware

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/config"
)

// AuditConfig controls which actions are persisted to the audit trail.
type AuditConfig struct {
	Enabled bool
	// Methods that should be audited (mutations by default).
	Methods []string
}

// DefaultAuditConfig returns a sensible default audit policy.
func DefaultAuditConfig() AuditConfig {
	return AuditConfig{
		Enabled: true,
		Methods: []string{"POST", "PUT", "PATCH", "DELETE"},
	}
}

// AuditLogger persists an audit record (who/what/when) for sensitive actions.
// [P1]
//
// STUB: replace with your real audit sink (DB table or outbox event).
func AuditLogger(_ *config.Config) gin.HandlerFunc {
	ac := DefaultAuditConfig()
	auditable := make(map[string]struct{}, len(ac.Methods))
	for _, m := range ac.Methods {
		auditable[m] = struct{}{}
	}
	return func(c *gin.Context) {
		c.Next()
		if !ac.Enabled {
			return
		}
		if _, ok := auditable[c.Request.Method]; !ok {
			return
		}
		// TODO: persist {actor, method, path, status, request_id, time}.
	}
}
