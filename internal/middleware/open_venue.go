package middleware

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// VenueStatusLookup returns a live venue's status by slug.
type VenueStatusLookup func(ctx context.Context, slug string) (domain.VenueStatus, error)

// RequireOpenVenue tells the staff of a suspended or closed venue why they
// cannot sign in. It only explains: the session store refuses them anyway, and
// an unknown venue goes on to the handler's usual "invalid credentials".
func RequireOpenVenue(lookup VenueStatusLookup, supportEmail func() string) gin.HandlerFunc {
	return func(c *gin.Context) {
		status, err := lookup(c.Request.Context(), peekSignIn(c).VenueSlug)
		if err != nil || status == domain.VenueActive {
			c.Next()
			return
		}
		msg := "this venue is suspended"
		if status == domain.VenueClosed {
			msg = "this venue is closed"
		}
		if email := supportEmail(); email != "" {
			msg += ", contact " + email
		}
		response.Forbidden(c, msg)
	}
}

// PublicVenue answers 404 on the guest pages of a venue that is not open.
func PublicVenue(lookup VenueStatusLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		if status, err := lookup(c.Request.Context(), c.Param("slug")); err != nil || status != domain.VenueActive {
			response.NotFound(c, "not found")
			return
		}
		c.Next()
	}
}
