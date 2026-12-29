package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/pkg/response"
)

// BodyLimitException gives one route (its registered pattern) its own cap.
type BodyLimitException struct {
	Route   string
	Limit   int64
	Message string
}

// BodySizeLimit caps the request body to n bytes to protect against oversized
// payloads. Reads beyond the limit fail when the handler decodes the body. [P0]
//
// Routes that legitimately carry more (image uploads) are listed as exceptions;
// every other route keeps the strict default.
func BodySizeLimit(fallback int64, exceptions ...BodyLimitException) gin.HandlerFunc {
	return func(c *gin.Context) {
		n, message := fallback, "request body too large"
		for _, e := range exceptions {
			if c.FullPath() == e.Route {
				n, message = e.Limit, e.Message
			}
		}
		if c.Request.ContentLength > n {
			response.BadRequest(c, message, nil)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, n)
		c.Next()
	}
}
