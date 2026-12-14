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

	// ErrMustChangePassword signals the credential is valid but a temporary
	// password must be changed before the account can be used further.
	ErrMustChangePassword = errors.New("password change required")
	// ErrCaptchaRequired signals the client must solve a captcha and retry.
	ErrCaptchaRequired = errors.New("captcha required")
	// ErrMFARequired signals the password step passed but a second factor is needed.
	ErrMFARequired = errors.New("mfa required")
	// ErrMFAInvalid signals a wrong/expired MFA or recovery code.
	ErrMFAInvalid = errors.New("invalid mfa code")
	// ErrMFAAlreadyEnabled / ErrMFANotEnabled guard enrollment state.
	ErrMFAAlreadyEnabled = errors.New("mfa already enabled")
	ErrMFANotEnabled     = errors.New("mfa not enabled")
	// ErrIdentityLinked signals a provider identity is already linked elsewhere.
	ErrIdentityLinked = errors.New("identity already linked to another account")

	// Tenancy & subscription
	ErrTenantMismatch = errors.New("resource belongs to another tenant")
	ErrSubscription   = errors.New("subscription required or expired")
	ErrModuleDisabled = errors.New("feature module is not enabled")
	// ErrUpgradeRequired signals the venue's current plan does not include the
	// requested feature (as opposed to the owner having switched it off). The
	// frontend uses it to show an upsell. Maps to 402.
	ErrUpgradeRequired = errors.New("feature not included in the current plan")

	// Payments
	// ErrPaymentFailed signals a payment provider declined or could not process
	// the charge (as opposed to bad input, which is ErrInvalidInput).
	ErrPaymentFailed = errors.New("payment failed")
)
