package middleware

import (
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/config"
)

// CORS configures cross-origin access from the allowed origins in config.
// Production config is validated elsewhere to reject the "*" wildcard. [P0]
func CORS(cfg *config.Config) gin.HandlerFunc {
	c := cors.Config{
		AllowOrigins:     cfg.CORS.AllowedOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization", "Idempotency-Key", "X-Device-Fingerprint"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}
	// cors rejects AllowCredentials together with the "*" wildcard.
	for _, o := range cfg.CORS.AllowedOrigins {
		if o == "*" {
			c.AllowCredentials = false
			c.AllowAllOrigins = true
			c.AllowOrigins = nil
			break
		}
	}
	return cors.New(c)
}
