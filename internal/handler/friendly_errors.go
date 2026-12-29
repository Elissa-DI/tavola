package handler

import (
	"errors"
	"io"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/middleware"
	"github.com/Elissa-DI/tavola/pkg/response"
	"github.com/Elissa-DI/tavola/pkg/validator"
)

// sensitiveLimiter slows guessing on endpoints that check the current password.
// It counts per user, on top of the account lock.
var sensitiveLimiter = middleware.Limiter{
	Name: "sensitive", Limit: 10, Window: middleware.LoginLimiter.Window,
	Key: func(c *gin.Context) string { return c.GetString(middleware.UserIDKey) },
}

// detail strips the sentinel's own words from a wrapped error, leaving the
// sentence written for people.
func detail(err, sentinel error) string {
	return strings.TrimPrefix(err.Error(), sentinel.Error()+": ")
}

// respondWithDetail answers conflicts, bad input and declined payments with
// their own message, and leaves the rest to respondError.
func respondWithDetail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, domain.ErrConflict):
		response.Conflict(c, detail(err, domain.ErrConflict))
	case errors.Is(err, domain.ErrInvalidInput):
		response.UnprocessableEntity(c, detail(err, domain.ErrInvalidInput), nil)
	case errors.Is(err, domain.ErrPaymentFailed):
		response.PaymentRequired(c, detail(err, domain.ErrPaymentFailed))
	default:
		respondError(c, err)
	}
}

// respondAccountError answers failed re-authentication with a machine-readable
// code. These are 422 and not 401: a 401 makes clients refresh the token and
// replay the request, which would count one mistake twice.
func respondAccountError(c *gin.Context, err error) {
	code := func(v string) gin.H { return gin.H{"code": v} }
	switch {
	case errors.Is(err, domain.ErrWrongPassword):
		response.UnprocessableEntity(c, "that password is incorrect", code("wrong_password"))
	case errors.Is(err, domain.ErrMFARequired):
		response.UnprocessableEntity(c, "enter the code from your authenticator app", code("mfa_required"))
	case errors.Is(err, domain.ErrMFAInvalid):
		response.UnprocessableEntity(c, "that code is wrong or has expired", code("mfa_invalid"))
	case errors.Is(err, domain.ErrPasswordNotSet):
		response.UnprocessableEntity(c, "set a password first, then try again", code("password_not_set"))
	case errors.Is(err, domain.ErrLastOwner):
		response.UnprocessableEntity(c, "you are the only owner of this venue. Make someone else an owner first", code("last_owner"))
	case errors.Is(err, domain.ErrAccountLocked):
		response.TooManyRequests(c, "too many wrong attempts. Try again in a few minutes")
	default:
		respondWithDetail(c, err)
	}
}

// bindOptionalJSON is bindJSON for endpoints whose body may be left out.
func bindOptionalJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil && !errors.Is(err, io.EOF) {
		response.BadRequest(c, "invalid request body", err.Error())
		return false
	}
	if errs := validator.Validate(dst); errs != nil {
		response.UnprocessableEntity(c, "validation failed", errs)
		return false
	}
	return true
}
