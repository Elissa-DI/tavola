package middleware

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

// AuditEntry is one record for the audit trail.
type AuditEntry struct {
	VenueID   *uuid.UUID
	ActorID   *uuid.UUID
	Action    string
	Path      string
	Status    int
	RequestID string
	IP        string
}

// AuditRecorder persists audit entries. Implemented by the audit service.
type AuditRecorder interface {
	Record(ctx context.Context, venueID, actorID *uuid.UUID, action, path string, status int, requestID, ip string) error
}

// AuditConfig controls which actions are persisted.
type AuditConfig struct {
	Enabled bool
	Methods []string
}

// DefaultAuditConfig audits mutations by default.
func DefaultAuditConfig() AuditConfig {
	return AuditConfig{Enabled: true, Methods: []string{"POST", "PUT", "PATCH", "DELETE"}}
}

// AuditLogger persists an audit record (who/what/when) for mutating requests.
// With a nil recorder it does nothing. The write uses a context detached from
// the request so it survives after the response is sent. [P1]
func AuditLogger(rec AuditRecorder) gin.HandlerFunc {
	ac := DefaultAuditConfig()
	auditable := make(map[string]struct{}, len(ac.Methods))
	for _, m := range ac.Methods {
		auditable[m] = struct{}{}
	}
	return func(c *gin.Context) {
		c.Next()
		if rec == nil || !ac.Enabled {
			return
		}
		if _, ok := auditable[c.Request.Method]; !ok {
			return
		}
		entry := AuditEntry{
			VenueID:   parseUUIDPtr(c, VenueIDKey),
			ActorID:   parseUUIDPtr(c, UserIDKey),
			Action:    c.Request.Method,
			Path:      c.FullPath(),
			Status:    c.Writer.Status(),
			RequestID: c.GetString(RequestIDKey),
			IP:        c.ClientIP(),
		}
		// Detach from the request context so completion/cancel won't abort it.
		ctx := context.WithoutCancel(c.Request.Context())
		go func() {
			if err := rec.Record(ctx, entry.VenueID, entry.ActorID, entry.Action,
				entry.Path, entry.Status, entry.RequestID, entry.IP); err != nil {
				log.Warn().Err(err).Msg("audit: failed to record entry")
			}
		}()
	}
}

func parseUUIDPtr(c *gin.Context, key string) *uuid.UUID {
	v := c.GetString(key)
	if v == "" {
		return nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil
	}
	return &id
}
