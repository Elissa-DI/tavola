// Package service holds business logic. Services depend on repository
// interfaces and domain types only — never on a concrete database package.
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
	"github.com/Elissa-DI/tavola/pkg/jwt"
)

// dummyHash is a real bcrypt hash computed once at startup. Login compares
// against it when the email/venue does not exist, so the work factor is spent
// either way and response time does not reveal whether an account exists
// (constant-time login). The plaintext is irrelevant and never used.
var dummyHash, _ = hash.Password("timing-equalizer-value-not-a-credential")

// MFAVerifier checks a login-time second factor for a user. Implemented by
// MFAService; nil disables MFA handling.
type MFAVerifier interface {
	VerifyCode(ctx context.Context, user *domain.User, code string) (bool, error)
}

// AuthService handles venue-user login, token refresh, logout and the password
// lifecycle (change, forgot, reset). Venue onboarding lives in VenueService.
type AuthService struct {
	venues   repository.VenueRepository
	users    repository.UserRepository
	roles    repository.RoleRepository
	sessions repository.SessionRepository
	resets   repository.PasswordResetRepository
	inviter  *Inviter
	mfa      MFAVerifier
	reauth   *Reauthenticator
	jwt      *jwt.Manager
	cfg      *config.Config
}

// NewAuthService constructs an AuthService.
func NewAuthService(
	venues repository.VenueRepository,
	users repository.UserRepository,
	roles repository.RoleRepository,
	sessions repository.SessionRepository,
	resets repository.PasswordResetRepository,
	inviter *Inviter,
	mfa MFAVerifier,
	jwtMgr *jwt.Manager,
	cfg *config.Config,
) *AuthService {
	return &AuthService{
		venues: venues, users: users, roles: roles, sessions: sessions,
		resets: resets, inviter: inviter, mfa: mfa, jwt: jwtMgr, cfg: cfg,
		reauth: NewReauthenticator(users, mfa, cfg),
	}
}

// AuthResult carries issued tokens and the authenticated principal.
type AuthResult struct {
	AccessToken        string        `json:"access_token,omitempty"`
	RefreshToken       string        `json:"refresh_token,omitempty"`
	ExpiresIn          int           `json:"expires_in,omitempty"` // access token lifetime, seconds
	MustChangePassword bool          `json:"must_change_password,omitempty"`
	MFARequired        bool          `json:"mfa_required,omitempty"`
	MFAToken           string        `json:"mfa_token,omitempty"` // exchange with a code to finish login
	User               *domain.User  `json:"user,omitempty"`
	Venue              *domain.Venue `json:"venue,omitempty"`
}

// Login authenticates a user within a venue (by slug) and issues tokens. It
// enforces the DB-backed account lockout and reports whether a temporary
// password must still be changed.
func (s *AuthService) Login(ctx context.Context, venueSlug, email, password, ua, ip string) (*AuthResult, error) {
	venue, err := s.venues.GetBySlug(ctx, venueSlug)
	if err != nil {
		// Still spend time hashing so a missing venue is indistinguishable.
		_ = hash.Compare(dummyHash, password)
		return nil, domain.ErrInvalidCreds
	}
	user, err := s.users.GetByEmail(ctx, venue.ID, email)
	if err != nil {
		_ = hash.Compare(dummyHash, password) // constant-time: unknown email
		return nil, domain.ErrInvalidCreds
	}
	if user.IsLocked() {
		return nil, domain.ErrAccountLocked
	}
	if blocked(user) {
		return nil, domain.ErrForbidden
	}
	if !hash.Compare(user.PasswordHash, password) {
		locked, ferr := recordFailure(ctx, s.users, user.ID, s.cfg.Auth.MaxFailedLogins, s.cfg.Auth.LockDuration)
		if locked && ferr == nil {
			return nil, domain.ErrAccountLocked
		}
		return nil, domain.ErrInvalidCreds
	}
	// With MFA on, the count is cleared by the second step: otherwise somebody who
	// knows the password could reset it between guesses at the code.
	if !user.MFAEnabled {
		_ = s.users.ResetLoginState(ctx, user.ID)
	}
	return s.completeLogin(ctx, user, venue, ua, ip)
}

// completeLogin issues tokens, unless MFA is enabled — then it returns a
// short-lived MFA challenge token to be exchanged (with a code) via MFAVerify.
func (s *AuthService) completeLogin(ctx context.Context, user *domain.User, venue *domain.Venue, ua, ip string) (*AuthResult, error) {
	if user.MFAEnabled && s.mfa != nil {
		tok, err := s.jwt.Generate(jwt.Claims{UserID: user.ID, VenueID: venue.ID, Type: jwt.MFAToken})
		if err != nil {
			return nil, err
		}
		return &AuthResult{MFARequired: true, MFAToken: tok}, nil
	}
	return s.issue(ctx, user, venue, ua, ip)
}

// CompleteLogin is the public entry used by federated sign-in once a provider
// identity has been verified and mapped to a venue user.
func (s *AuthService) CompleteLogin(ctx context.Context, user *domain.User, venue *domain.Venue, ua, ip string) (*AuthResult, error) {
	return s.completeLogin(ctx, user, venue, ua, ip)
}

// MFAVerify exchanges an MFA challenge token plus a valid code (TOTP or recovery)
// for a real token pair, completing a login that required a second factor.
func (s *AuthService) MFAVerify(ctx context.Context, mfaToken, code, ua, ip string) (*AuthResult, error) {
	claims, err := s.jwt.Validate(mfaToken)
	if err != nil || claims.Type != jwt.MFAToken {
		return nil, domain.ErrUnauthorized
	}
	venue, err := s.venues.GetByID(ctx, claims.VenueID)
	if err != nil {
		return nil, domain.ErrUnauthorized
	}
	user, err := s.users.GetByID(ctx, claims.VenueID, claims.UserID)
	if err != nil {
		return nil, domain.ErrUnauthorized
	}
	if blocked(user) {
		return nil, domain.ErrForbidden // suspended between the two steps
	}
	if user.IsLocked() {
		return nil, domain.ErrAccountLocked
	}
	if s.mfa == nil {
		return nil, domain.ErrMFANotEnabled
	}
	ok, err := s.mfa.VerifyCode(ctx, user, code)
	if err != nil {
		return nil, err
	}
	if !ok {
		locked, ferr := recordFailure(ctx, s.users, user.ID, s.cfg.Auth.MaxFailedLogins, s.cfg.Auth.LockDuration)
		if locked && ferr == nil {
			return nil, domain.ErrAccountLocked
		}
		return nil, domain.ErrMFAInvalid
	}
	_ = s.users.ResetLoginState(ctx, user.ID)
	return s.issue(ctx, user, venue, ua, ip)
}

// Refresh validates a refresh token, rotates the session and issues new tokens.
// It performs reuse detection: presenting a token that no longer matches the
// stored hash of an otherwise-active session is treated as theft — the session
// is revoked so neither party can use it.
func (s *AuthService) Refresh(ctx context.Context, refreshToken, ua, ip string) (*AuthResult, error) {
	claims, err := s.jwt.Validate(refreshToken)
	if err != nil || claims.Type != jwt.RefreshToken {
		return nil, domain.ErrUnauthorized
	}
	sess, err := s.sessions.GetByID(ctx, claims.SessionID)
	if err != nil {
		return nil, domain.ErrUnauthorized
	}
	if !sess.IsActive() {
		return nil, domain.ErrUnauthorized
	}
	if sess.RefreshTokenHash != hashToken(refreshToken) {
		// An active session presented with a stale token → replay of a rotated
		// token. Revoke the whole session chain defensively.
		_ = s.sessions.Revoke(ctx, sess.ID)
		return nil, domain.ErrUnauthorized
	}
	venue, err := s.venues.GetByID(ctx, sess.VenueID)
	if err != nil {
		return nil, err
	}
	user, err := s.users.GetByID(ctx, sess.VenueID, sess.UserID)
	if err != nil {
		return nil, err
	}
	if blocked(user) {
		_ = s.sessions.Revoke(ctx, sess.ID)
		return nil, domain.ErrUnauthorized
	}

	roles, perms, err := s.resolve(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	newRefresh, err := s.jwt.Generate(jwt.Claims{
		UserID: user.ID, VenueID: venue.ID, SessionID: sess.ID, Type: jwt.RefreshToken,
	})
	if err != nil {
		return nil, err
	}
	if err := s.sessions.Rotate(ctx, sess.ID, hashToken(newRefresh), time.Now().Add(s.cfg.JWT.RefreshTTL)); err != nil {
		return nil, err
	}
	access, err := s.jwt.Generate(jwt.Claims{
		UserID: user.ID, VenueID: venue.ID, SessionID: sess.ID,
		Roles: roles, Perms: perms, MustChange: user.MustChangePassword, Type: jwt.AccessToken,
	})
	if err != nil {
		return nil, err
	}
	return &AuthResult{
		AccessToken: access, RefreshToken: newRefresh,
		ExpiresIn:          int(s.cfg.JWT.AccessTTL.Seconds()),
		MustChangePassword: user.MustChangePassword,
		User:               user, Venue: venue,
	}, nil
}

// Logout revokes the session behind the given id.
func (s *AuthService) Logout(ctx context.Context, sessionID uuid.UUID) error {
	return s.sessions.Revoke(ctx, sessionID)
}

// ChangePassword verifies the current password and sets a new one, clearing the
// must-change flag and revoking every OTHER session for the user (the current
// session stays alive so the client is not logged out mid-request).
func (s *AuthService) ChangePassword(ctx context.Context, venueID, userID, currentSession uuid.UUID, oldPassword, newPassword string) error {
	if !validatePasswordStrength(newPassword) {
		return fmt.Errorf("%w: password must be 8-200 characters", domain.ErrInvalidInput)
	}
	user, err := s.users.GetByID(ctx, venueID, userID)
	if err != nil {
		return err
	}
	if err := s.reauth.Password(ctx, user, oldPassword); err != nil {
		return err
	}
	pwHash, err := hash.Password(newPassword)
	if err != nil {
		return err
	}
	if err := s.users.SetPassword(ctx, userID, pwHash, false); err != nil {
		return err
	}
	return s.sessions.RevokeAllForUserExcept(ctx, userID, currentSession)
}

// ForgotPassword issues a reset token and emails a branded reset link. To avoid
// leaking which emails exist, it returns nil whether or not the user was found.
func (s *AuthService) ForgotPassword(ctx context.Context, venueSlug, email string) error {
	venue, err := s.venues.GetBySlug(ctx, venueSlug)
	if err != nil {
		return nil
	}
	user, err := s.users.GetByEmail(ctx, venue.ID, email)
	if err != nil {
		return nil
	}
	return s.inviter.SendReset(ctx, user, venue.Name)
}

// ResetPassword consumes a reset token and sets a new password, then revokes
// every session for the user (a credential reset invalidates all logins).
func (s *AuthService) ResetPassword(ctx context.Context, rawToken, newPassword string) error {
	if !validatePasswordStrength(newPassword) {
		return fmt.Errorf("%w: password must be 8-200 characters", domain.ErrInvalidInput)
	}
	tok, err := s.resets.GetByHash(ctx, hashToken(rawToken))
	if err != nil {
		return domain.ErrUnauthorized
	}
	if !tok.IsUsable() {
		return domain.ErrUnauthorized
	}
	pwHash, err := hash.Password(newPassword)
	if err != nil {
		return err
	}
	if err := s.users.SetPassword(ctx, tok.UserID, pwHash, false); err != nil {
		return err
	}
	// Completing a reset/invite proves control of the mailbox the link was sent
	// to, so we can treat the address as verified.
	_ = s.users.SetEmailVerified(ctx, tok.UserID)
	_ = s.resets.MarkUsed(ctx, tok.ID)
	_ = s.resets.DeleteForUser(ctx, tok.UserID)
	return s.sessions.RevokeAllForUser(ctx, tok.UserID)
}

// --- helpers ---

// issue creates a session and returns a fresh token pair.
func (s *AuthService) issue(ctx context.Context, user *domain.User, venue *domain.Venue, ua, ip string) (*AuthResult, error) {
	// The first sign-in, however it happens, completes an invitation. Orders and
	// waiter calls are only routed to active staff.
	if user.Status == domain.UserInvited {
		if err := s.users.ActivateInvited(ctx, user.ID); err != nil {
			return nil, err
		}
		user.Status = domain.UserActive
	}
	roles, perms, err := s.resolve(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	sessionID := uuid.New()
	refresh, err := s.jwt.Generate(jwt.Claims{
		UserID: user.ID, VenueID: venue.ID, SessionID: sessionID, Type: jwt.RefreshToken,
	})
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if err := s.sessions.Create(ctx, &domain.Session{
		ID: sessionID, UserID: user.ID, VenueID: venue.ID,
		RefreshTokenHash: hashToken(refresh), UserAgent: ua, IP: ip,
		ExpiresAt: now.Add(s.cfg.JWT.RefreshTTL), CreatedAt: now,
	}); err != nil {
		return nil, err
	}
	access, err := s.jwt.Generate(jwt.Claims{
		UserID: user.ID, VenueID: venue.ID, SessionID: sessionID,
		Roles: roles, Perms: perms, MustChange: user.MustChangePassword, Type: jwt.AccessToken,
	})
	if err != nil {
		return nil, err
	}
	return &AuthResult{
		AccessToken: access, RefreshToken: refresh,
		ExpiresIn:          int(s.cfg.JWT.AccessTTL.Seconds()),
		MustChangePassword: user.MustChangePassword,
		User:               user, Venue: venue,
	}, nil
}

// resolve returns the user's role names and the union of their permissions.
func (s *AuthService) resolve(ctx context.Context, userID uuid.UUID) (roles, perms []string, err error) {
	rs, err := s.roles.RolesForUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]struct{}{}
	for _, r := range rs {
		roles = append(roles, r.Name)
		for _, p := range r.Permissions {
			if _, ok := seen[p]; !ok {
				seen[p] = struct{}{}
				perms = append(perms, p)
			}
		}
	}
	return roles, perms, nil
}

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}
