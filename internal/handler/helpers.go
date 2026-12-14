package handler

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/middleware"
	"github.com/Elissa-DI/tavola/pkg/response"
	"github.com/Elissa-DI/tavola/pkg/validator"
)

// actorUserID returns the authenticated user's id from the context.
func actorUserID(c *gin.Context) (uuid.UUID, bool) {
	return ctxUUID(c, middleware.UserIDKey)
}

// venueID returns the tenant venue id from the context.
func venueID(c *gin.Context) (uuid.UUID, bool) {
	return ctxUUID(c, middleware.VenueIDKey)
}

// sessionID returns the authenticated session id from the context.
func sessionID(c *gin.Context) (uuid.UUID, bool) {
	return ctxUUID(c, middleware.SessionIDKey)
}

// platformAdminID returns the authenticated platform admin id from the context.
func platformAdminID(c *gin.Context) (uuid.UUID, bool) {
	return ctxUUID(c, middleware.PlatformAdminIDKey)
}

// deviceFingerprint reads the client-supplied device fingerprint header. The
// frontend computes it (e.g. a stable hash of device/browser signals) and sends
// it as X-Device-Fingerprint; it is combined with the IP for captcha gating.
func deviceFingerprint(c *gin.Context) string {
	return c.GetHeader("X-Device-Fingerprint")
}

// pathID parses a UUID path parameter, writing a 400 and returning false on a
// malformed value.
func pathID(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		response.BadRequest(c, "invalid "+name, nil)
		return uuid.Nil, false
	}
	return id, true
}

func ctxUUID(c *gin.Context, key string) (uuid.UUID, bool) {
	s := c.GetString(key)
	if s == "" {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, false
	}
	return id, true
}

// bindJSON binds and validates a request DTO, writing an error response and
// returning false on failure.
func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		response.BadRequest(c, "invalid request body", err.Error())
		return false
	}
	if errs := validator.Validate(dst); errs != nil {
		response.UnprocessableEntity(c, "validation failed", errs)
		return false
	}
	return true
}

// respondError maps a domain sentinel error to the right HTTP response.
func respondError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		response.NotFound(c, "not found")
	case errors.Is(err, domain.ErrConflict):
		response.Conflict(c, "already exists")
	case errors.Is(err, domain.ErrInvalidInput):
		response.UnprocessableEntity(c, err.Error(), nil)
	case errors.Is(err, domain.ErrInvalidCreds):
		response.Unauthorized(c, "invalid credentials")
	case errors.Is(err, domain.ErrAccountLocked):
		response.TooManyRequests(c, "account temporarily locked due to repeated failed logins")
	case errors.Is(err, domain.ErrMustChangePassword):
		response.Forbidden(c, "password change required")
	case errors.Is(err, domain.ErrUnauthorized), errors.Is(err, domain.ErrTokenExpired):
		response.Unauthorized(c, "unauthorized")
	case errors.Is(err, domain.ErrMFAInvalid):
		response.Unauthorized(c, "invalid or expired code")
	case errors.Is(err, domain.ErrMFARequired):
		response.Unauthorized(c, "multi-factor authentication required")
	case errors.Is(err, domain.ErrMFAAlreadyEnabled):
		response.Conflict(c, "multi-factor authentication is already enabled")
	case errors.Is(err, domain.ErrMFANotEnabled):
		response.UnprocessableEntity(c, "multi-factor authentication is not enabled", nil)
	case errors.Is(err, domain.ErrIdentityLinked):
		response.Conflict(c, "this identity is already linked to another account")
	case errors.Is(err, domain.ErrForbidden):
		response.Forbidden(c, "forbidden")
	case errors.Is(err, domain.ErrModuleDisabled):
		response.Forbidden(c, "feature is not enabled for this venue")
	case errors.Is(err, domain.ErrSubscription):
		response.Forbidden(c, "subscription required or expired")
	case errors.Is(err, domain.ErrUpgradeRequired):
		response.PaymentRequired(c, err.Error())
	case errors.Is(err, domain.ErrPaymentFailed):
		response.PaymentRequired(c, err.Error())
	default:
		log.Error().Err(err).Str("path", c.FullPath()).Msg("unhandled service error")
		response.InternalError(c, "internal server error")
	}
}
