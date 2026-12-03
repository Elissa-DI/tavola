package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// SecurityHeaders sets a baseline of defensive HTTP response headers. [P0]
//
// The default policy is a strict `default-src 'none'` suited to a JSON API.
// The Swagger UI (/swagger) is an exception: it is a self-hosted HTML app that
// needs to load its own scripts, styles, images and fonts, so it gets a
// relaxed, self-scoped policy. Everything else keeps the strict policy.
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")

		if strings.HasPrefix(c.Request.URL.Path, "/swagger") {
			h.Set("Content-Security-Policy",
				"default-src 'self'; script-src 'self' 'unsafe-inline'; "+
					"style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:")
			// Swagger UI's "Try it out" is same-origin; no framing needed.
			h.Set("X-Frame-Options", "SAMEORIGIN")
		} else {
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			h.Set("X-Frame-Options", "DENY")
		}
		c.Next()
	}
}
