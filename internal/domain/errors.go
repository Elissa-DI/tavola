package domain

import "errors"

// Sentinel errors returned by services. Handlers translate these to HTTP status
// codes with errors.Is checks. Never leak raw DB errors past the service layer.
var (
	// Generic
	ErrNotFound     = errors.New("resource not found")
	ErrConflict     = errors.New("resource already exists")
	ErrInvalidInput = errors.New("invalid input")

	// Auth & access
	ErrUnauthorized  = errors.New("unauthorized")
	ErrForbidden     = errors.New("forbidden")
	ErrInvalidCreds  = errors.New("invalid credentials")
	ErrTokenExpired  = errors.New("token expired")
	ErrAccountLocked = errors.New("account locked")

	// Tenancy & subscription
	ErrTenantMismatch = errors.New("resource belongs to another tenant")
	ErrSubscription   = errors.New("subscription required or expired")
	ErrModuleDisabled = errors.New("feature module is not enabled")
)
