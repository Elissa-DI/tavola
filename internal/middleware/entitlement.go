package middleware

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// FeatureResolver resolves a venue's current entitlements. It is satisfied by
// the service-layer EntitlementResolver. The middleware depends on this narrow
// interface, never on the concrete service.
type FeatureResolver interface {
	Resolve(ctx context.Context, venueID uuid.UUID) (domain.Entitlements, error)
}

// RequireFeature gates a route on the venue's subscription including a feature.
// It resolves entitlements server-side from the authenticated venue id and
// FAILS CLOSED: a resolver error denies the request, and a feature the plan does
// not include returns 402 so the frontend can show an upsell. Auth must run
// first. A nil resolver (billing subsystem not wired, e.g. DB disabled) lets the
// request through — such routes are only registered when a resolver exists. [P1]
func RequireFeature(resolver FeatureResolver, feature domain.Feature) gin.HandlerFunc {
	return func(c *gin.Context) {
		if resolver == nil {
			c.Next()
			return
		}
		venueID, err := uuid.Parse(c.GetString(VenueIDKey))
		if err != nil {
			response.Unauthorized(c, "no tenant context")
			return
		}
		ent, err := resolver.Resolve(c.Request.Context(), venueID)
		if err != nil {
			response.Forbidden(c, "unable to verify subscription entitlements")
			return
		}
		if !ent.Allows(feature) {
			response.PaymentRequired(c, "your plan does not include this feature")
			return
		}
		c.Next()
	}
}
