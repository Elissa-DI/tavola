package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/pkg/response"
)

// Recovery catches panics, logs the stack, and returns a clean 500 without
// leaking internals to the client. It must be the outermost middleware. [P0]
func Recovery() gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, err any) {
		log.Error().
			Interface("panic", err).
			Str("path", c.Request.URL.Path).
			Str("method", c.Request.Method).
			Msg("recovered from panic")
		if !c.Writer.Written() {
			response.InternalError(c, "internal server error")
		}
		c.AbortWithStatus(http.StatusInternalServerError)
	})
}
