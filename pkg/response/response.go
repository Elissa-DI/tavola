// Package response standardizes every HTTP response body into one envelope.
// Handlers must use these helpers instead of calling c.JSON directly.
package response

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Response is the standard JSON envelope for all non-list endpoints.
type Response struct {
	Success bool        `json:"success"`
	Message string      `json:"message,omitempty"`
	Data    interface{} `json:"data,omitempty"`
	Error   interface{} `json:"error,omitempty"`
}

// Pagination describes the paging of a list result.
type Pagination struct {
	Total   int `json:"total"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
	Pages   int `json:"pages"`
}

// PaginatedResponse is the envelope for list endpoints.
type PaginatedResponse struct {
	Success    bool        `json:"success"`
	Data       interface{} `json:"data"`
	Pagination Pagination  `json:"pagination"`
}

// --- success helpers ---

// OK writes a 200 response.
func OK(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, Response{Success: true, Data: data})
}

// Created writes a 201 response.
func Created(c *gin.Context, data interface{}) {
	c.JSON(http.StatusCreated, Response{Success: true, Data: data})
}

// Paginated writes a 200 list response with pagination metadata.
func Paginated(c *gin.Context, data interface{}, p Pagination) {
	if p.PerPage > 0 {
		p.Pages = (p.Total + p.PerPage - 1) / p.PerPage
	}
	c.JSON(http.StatusOK, PaginatedResponse{Success: true, Data: data, Pagination: p})
}

// --- error helpers ---

func fail(c *gin.Context, status int, message string, errPayload interface{}) {
	c.AbortWithStatusJSON(status, Response{Success: false, Message: message, Error: errPayload})
}

// BadRequest writes a 400 response.
func BadRequest(c *gin.Context, message string, errPayload interface{}) {
	fail(c, http.StatusBadRequest, message, errPayload)
}

// Unauthorized writes a 401 response.
func Unauthorized(c *gin.Context, message string) {
	fail(c, http.StatusUnauthorized, message, nil)
}

// PaymentRequired writes a 402 response (a payment was declined or could not
// be processed by the provider).
func PaymentRequired(c *gin.Context, message string) {
	fail(c, http.StatusPaymentRequired, message, nil)
}

// Forbidden writes a 403 response.
func Forbidden(c *gin.Context, message string) {
	fail(c, http.StatusForbidden, message, nil)
}

// NotFound writes a 404 response.
func NotFound(c *gin.Context, message string) {
	fail(c, http.StatusNotFound, message, nil)
}

// Conflict writes a 409 response.
func Conflict(c *gin.Context, message string) {
	fail(c, http.StatusConflict, message, nil)
}

// UnprocessableEntity writes a 422 response (typically validation errors).
func UnprocessableEntity(c *gin.Context, message string, errPayload interface{}) {
	fail(c, http.StatusUnprocessableEntity, message, errPayload)
}

// TooManyRequests writes a 429 response.
func TooManyRequests(c *gin.Context, message string) {
	fail(c, http.StatusTooManyRequests, message, nil)
}

// InternalError writes a 500 response. The real error is logged by the caller;
// clients receive only a generic message.
func InternalError(c *gin.Context, message string) {
	if message == "" {
		message = "internal server error"
	}
	fail(c, http.StatusInternalServerError, message, nil)
}
