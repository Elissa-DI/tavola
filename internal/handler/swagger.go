package handler

import (
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	// Generated OpenAPI docs (produced by `make swag`). The blank import
	// registers the spec with the swagger handler.
	_ "github.com/Elissa-DI/tavola/internal/docs"
)

// registerSwagger serves the interactive API docs at /swagger/index.html.
func registerSwagger(r *gin.Engine) {
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
}
