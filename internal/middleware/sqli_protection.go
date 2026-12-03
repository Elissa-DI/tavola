package middleware

import (
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/config"
)

// SQLInjection is heuristic defense-in-depth that scans inputs for obvious
// injection patterns. In production it blocks; in development it logs only.
// Parameterized SQL in the repositories remains the primary control. [P3]
//
// STUB: replace with your real heuristic scanner.
func SQLInjection(_ *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		// TODO: scan query/body for suspicious tokens; block in prod, log in dev.
		c.Next()
	}
}
