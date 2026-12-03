package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/pkg/response"
)

// BodySizeLimit caps the request body to n bytes to protect against oversized
// payloads. Reads beyond the limit fail when the handler decodes the body. [P0]
func BodySizeLimit(n int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.ContentLength > n {
			response.BadRequest(c, "request body too large", nil)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, n)
		c.Next()
	}
}
