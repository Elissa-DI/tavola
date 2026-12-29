package handler

import (
	"errors"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/captcha"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/security"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// AuthHandler exposes venue-user authentication and the password lifecycle.
type AuthHandler struct {
	auth         *service.AuthService
	attempts     *security.AttemptTracker
	captcha      captcha.Verifier
	captchaAfter int
}

// NewAuthHandler constructs an AuthHandler.
func NewAuthHandler(auth *service.AuthService, attempts *security.AttemptTracker, cap captcha.Verifier, captchaAfter int) *AuthHandler {
	return &AuthHandler{auth: auth, attempts: attempts, captcha: cap, captchaAfter: captchaAfter}
}

type loginRequest struct {
	VenueSlug    string `json:"venue_slug" validate:"required"`
	Email        string `json:"email" validate:"required,email"`
	Password     string `json:"password" validate:"required"`
	CaptchaToken string `json:"captcha_token"`
}

// Login authenticates a user within a venue.
// @Summary  Log in
// @Tags     auth
// @Accept   json
// @Produce  json
// @Param    X-Device-Fingerprint header string false "device fingerprint for abuse protection"
// @Param    body body loginRequest true "credentials"
// @Success  200 {object} response.Response
// @Router   /auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if !bindJSON(c, &req) {
		return
	}
	ctx := c.Request.Context()
	identity := security.Identity(c.ClientIP(), deviceFingerprint(c))

	// Captcha gate: once this client has failed enough recent attempts, a valid
	// captcha is required before the password is even checked.
	if h.attempts.Count(ctx, identity) >= h.captchaAfter {
		if req.CaptchaToken == "" {
			response.BadRequest(c, "captcha required", gin.H{"captcha_required": true})
			return
		}
		ok, err := h.captcha.Verify(ctx, req.CaptchaToken, c.ClientIP())
		if err != nil || !ok {
			response.BadRequest(c, "captcha verification failed", gin.H{"captcha_required": true})
			return
		}
	}

	res, err := h.auth.Login(ctx, req.VenueSlug, req.Email, req.Password,
		c.Request.UserAgent(), c.ClientIP())
	if err != nil {
		if errors.Is(err, domain.ErrInvalidCreds) {
			h.attempts.Fail(ctx, identity)
		}
		respondError(c, err)
		return
	}
	h.attempts.Reset(ctx, identity)
	response.OK(c, res)
}

type mfaVerifyRequest struct {
	MFAToken string `json:"mfa_token" validate:"required"`
	Code     string `json:"code" validate:"required"`
}

// MFAVerify completes a login that required a second factor: it exchanges the
// short-lived MFA challenge token plus a TOTP or recovery code for real tokens.
// @Summary  Complete MFA login
// @Tags     auth
// @Accept   json
// @Produce  json
// @Param    body body mfaVerifyRequest true "mfa challenge + code"
// @Success  200 {object} response.Response
// @Router   /auth/mfa/verify [post]
func (h *AuthHandler) MFAVerify(c *gin.Context) {
	var req mfaVerifyRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.auth.MFAVerify(c.Request.Context(), req.MFAToken, req.Code,
		c.Request.UserAgent(), c.ClientIP())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token" validate:"required"`
}

// Refresh rotates the session and issues new tokens.
// @Summary  Refresh tokens
// @Tags     auth
// @Accept   json
// @Produce  json
// @Param    body body refreshRequest true "refresh token"
// @Success  200 {object} response.Response
// @Router   /auth/refresh [post]
func (h *AuthHandler) Refresh(c *gin.Context) {
	var req refreshRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.auth.Refresh(c.Request.Context(), req.RefreshToken,
		c.Request.UserAgent(), c.ClientIP())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

// Logout revokes the current session.
// @Summary  Log out
// @Tags     auth
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /auth/logout [post]
func (h *AuthHandler) Logout(c *gin.Context) {
	sid, ok := sessionID(c)
	if !ok {
		response.Unauthorized(c, "no active session")
		return
	}
	if err := h.auth.Logout(c.Request.Context(), sid); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"logged_out": true})
}

type forgotPasswordRequest struct {
	VenueSlug string `json:"venue_slug" validate:"required"`
	Email     string `json:"email" validate:"required,email"`
}

// ForgotPassword starts the password reset flow (always returns 200).
// @Summary  Request a password reset
// @Tags     auth
// @Accept   json
// @Produce  json
// @Param    body body forgotPasswordRequest true "account"
// @Success  200 {object} response.Response
// @Router   /auth/forgot-password [post]
func (h *AuthHandler) ForgotPassword(c *gin.Context) {
	var req forgotPasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.auth.ForgotPassword(c.Request.Context(), req.VenueSlug, req.Email); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "if the account exists, a reset link has been sent"})
}

type resetPasswordRequest struct {
	Token       string `json:"token" validate:"required"`
	NewPassword string `json:"new_password" validate:"required,min=8,max=200"`
}

// ResetPassword completes the password reset flow.
// @Summary  Reset a password with a token
// @Tags     auth
// @Accept   json
// @Produce  json
// @Param    body body resetPasswordRequest true "reset"
// @Success  200 {object} response.Response
// @Router   /auth/reset-password [post]
func (h *AuthHandler) ResetPassword(c *gin.Context) {
	var req resetPasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.auth.ResetPassword(c.Request.Context(), req.Token, req.NewPassword); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "password updated, please sign in"})
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password" validate:"required"`
	NewPassword     string `json:"new_password" validate:"required,min=8,max=200"`
}

// ChangePassword updates the authenticated user's password.
// @Summary  Change password
// @Tags     auth
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body changePasswordRequest true "passwords"
// @Success  200 {object} response.Response
// @Router   /auth/change-password [post]
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var req changePasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	sid, _ := sessionID(c)
	if err := h.auth.ChangePassword(c.Request.Context(), vid, uid, sid,
		req.CurrentPassword, req.NewPassword); err != nil {
		respondAccountError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "password changed; refresh your token to continue"})
}

// Me returns the authenticated principal.
// @Summary  Current user
// @Tags     auth
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /auth/me [get]
func (h *AuthHandler) Me(c *gin.Context) {
	uid, _ := actorUserID(c)
	vid, _ := venueID(c)
	roles, _ := c.Get("user_roles")
	perms, _ := c.Get("user_perms")
	mustChange, _ := c.Get("must_change_password")
	permList := make([]string, 0)
	if set, ok := perms.(map[string]struct{}); ok {
		for p := range set {
			permList = append(permList, p)
		}
	}
	response.OK(c, gin.H{
		"user_id":              uid,
		"venue_id":             vid,
		"roles":                roles,
		"permissions":          permList,
		"must_change_password": mustChange,
	})
}
