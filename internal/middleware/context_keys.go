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
	// UserRoleKey holds the authenticated user's role.
	UserRoleKey = "user_role"
	// RestaurantIDKey holds the tenant (restaurant) the request operates on.
	RestaurantIDKey = "restaurant_id"
	// RequestIDKey holds a per-request correlation id.
	RequestIDKey = "request_id"
)
