// Package handler is the HTTP (gin) layer: bind → validate → call service →
// respond via pkg/response. Handlers stay thin so logic is unit-testable.
package handler

// Handlers aggregates every feature handler. Add fields as features are built
// (e.g. Auth *AuthHandler, Restaurant *RestaurantHandler) and wire them in the
// composition root (cmd/api/main.go).
type Handlers struct {
	Health *HealthHandler
}
