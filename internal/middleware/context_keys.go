// Package middleware holds every gin middleware. P0 middleware (recovery,
// headers, CORS, logging, body limit) is fully implemented here. The security
// and abuse-protection middleware (auth, session, rate limit, idempotency,
// SQLi, audit) are provided as working stubs with stable signatures; paste the
// production implementations over these files without changing the signatures.
package middleware

// Gin context keys set by middleware and read by handlers.
const (
	// UserIDKey holds the authenticated user's UUID (string form).
	UserIDKey = "user_id"
	// VenueIDKey holds the tenant (venue) the request operates on.
	VenueIDKey = "venue_id"
	// SessionIDKey holds the authenticated session's UUID (string form).
	SessionIDKey = "session_id"
	// UserRolesKey holds the authenticated user's role names ([]string).
	UserRolesKey = "user_roles"
	// UserPermsKey holds the authenticated user's permission set (map[string]struct{}).
	UserPermsKey = "user_perms"
	// RequestIDKey holds a per-request correlation id.
	RequestIDKey = "request_id"
	// MustChangeKey is true while the principal must change a temporary password.
	MustChangeKey = "must_change_password"
	// PlatformAdminIDKey holds the authenticated platform admin's UUID (string).
	PlatformAdminIDKey = "platform_admin_id"
)
