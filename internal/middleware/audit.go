package middleware

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// AuditRecorder stores audit entries. Implemented by the audit service.
type AuditRecorder interface {
	// Enqueue takes an entry without blocking or failing the request.
	Enqueue(e domain.AuditLog)
	// VerifyMFA returns who a valid MFA challenge token was issued to.
	VerifyMFA(token string) (userID, venueID uuid.UUID, ok bool)
}

const (
	maxAuditUserAgent = 512
	apiPrefix         = "/api/v1"
)

// auditSkipped are token renewals: clients send them every few minutes on their
// own, so they say nothing about what a person did.
var auditSkipped = map[string]bool{
	apiPrefix + "/auth/refresh":          true,
	apiPrefix + "/platform/auth/refresh": true,
}

// auditSignIn are the routes whose body names the person trying to get in.
var auditSignIn = map[string]bool{
	apiPrefix + "/auth/login":           true,
	apiPrefix + "/auth/mfa/verify":      true,
	apiPrefix + "/auth/oauth/signin":    true,
	apiPrefix + "/auth/forgot-password": true,
	apiPrefix + "/platform/auth/login":  true,
}

// AuditLogger records every mutating request on both planes: who, where, what
// and with which result. It never records bodies, passwords, tokens or raw
// paths. With a nil recorder it does nothing. [P1]
func AuditLogger(rec AuditRecorder) gin.HandlerFunc {
	return func(c *gin.Context) {
		route := c.FullPath()
		if rec == nil || route == "" || auditSkipped[route] || !isMutation(c.Request.Method) {
			c.Next()
			return
		}
		var claimed signInFields
		if auditSignIn[route] {
			claimed = peekSignIn(c)
		}
		defer func() {
			// A panic becomes a 500 in Recovery, which runs outside this one.
			if p := recover(); p != nil {
				rec.Enqueue(auditEntry(c, rec, route, claimed, http.StatusInternalServerError))
				panic(p)
			}
			rec.Enqueue(auditEntry(c, rec, route, claimed, c.Writer.Status()))
		}()
		c.Next()
	}
}

func isMutation(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

func auditEntry(c *gin.Context, rec AuditRecorder, route string, claimed signInFields, status int) domain.AuditLog {
	action, target := domain.AuditAction(c.Request.Method, route)
	e := domain.AuditLog{
		ID:         uuid.New(),
		ActorType:  domain.ActorAnonymous,
		Action:     action,
		Method:     c.Request.Method,
		Path:       route,
		TargetType: target,
		TargetID:   auditTargetID(c, route),
		Status:     status,
		RequestID:  c.GetString(RequestIDKey),
		IP:         c.ClientIP(),
		UserAgent:  strings.ToValidUTF8(c.Request.UserAgent(), ""),
		CreatedAt:  time.Now().UTC(),
	}
	if len(e.UserAgent) > maxAuditUserAgent {
		e.UserAgent = strings.ToValidUTF8(e.UserAgent[:maxAuditUserAgent], "")
	}

	switch {
	case c.GetString(PlatformAdminIDKey) != "":
		e.ActorType, e.ActorAdminID = domain.ActorPlatform, contextUUID(c, PlatformAdminIDKey)
		if strings.HasPrefix(route, apiPrefix+"/platform/venues/:id") {
			if id, err := uuid.Parse(c.Param("id")); err == nil {
				e.VenueID = &id
			}
		}
	case c.GetString(UserIDKey) != "":
		e.ActorType, e.ActorUserID = domain.ActorUser, contextUUID(c, UserIDKey)
		e.VenueID = contextUUID(c, VenueIDKey)
	case strings.HasPrefix(route, apiPrefix+"/public/"):
		e.ActorType, e.VenueSlug = domain.ActorGuest, c.Param("slug")
	case claimed.MFAToken != "":
		if userID, venueID, ok := rec.VerifyMFA(claimed.MFAToken); ok {
			e.VenueID = &venueID
			if status < 400 {
				e.ActorType, e.ActorUserID = domain.ActorUser, &userID
			} else {
				e.TargetType, e.TargetID = "user", userID.String()
			}
		}
	default:
		e.ActorEmail, e.VenueSlug = claimed.Email, claimed.VenueSlug
	}
	if id := contextUUID(c, auditVenueKey); id != nil {
		e.VenueID = id
	}
	return e
}

const (
	auditVenueKey  = "audit_venue"
	auditTargetKey = "audit_target"
)

// SetAuditVenue names the venue a platform request acted on when the route does
// not, e.g. for a user of that venue.
func SetAuditVenue(c *gin.Context, id uuid.UUID) { c.Set(auditVenueKey, id.String()) }

// SetAuditTarget names what a request created, since a POST route has no id.
func SetAuditTarget(c *gin.Context, id string) { c.Set(auditTargetKey, id) }

// auditKeyRe matches the readable keys platform routes use, such as "hotel".
var auditKeyRe = regexp.MustCompile(`^[a-z0-9_.-]{1,40}$`)

// auditTargetID is the last id in the path. Other values are left out: public
// routes carry table and tracking codes, which grant access.
func auditTargetID(c *gin.Context, route string) string {
	if id := c.GetString(auditTargetKey); id != "" {
		return id
	}
	if len(c.Params) == 0 {
		return ""
	}
	last := c.Params[len(c.Params)-1].Value
	if id, err := uuid.Parse(last); err == nil {
		return id.String()
	}
	if strings.HasPrefix(route, apiPrefix+"/platform/") && auditKeyRe.MatchString(last) {
		return last
	}
	return ""
}

func contextUUID(c *gin.Context, key string) *uuid.UUID {
	id, err := uuid.Parse(c.GetString(key))
	if err != nil {
		return nil
	}
	return &id
}
