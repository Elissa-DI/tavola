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
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
	"github.com/Elissa-DI/tavola/pkg/jwt"
	"github.com/Elissa-DI/tavola/pkg/secret"
)

// dummyHash is a real bcrypt hash computed once at startup. Login compares
// against it when the email/venue does not exist, so the work factor is spent
// either way and response time does not reveal whether an account exists
// (constant-time login). The plaintext is irrelevant and never used.
var dummyHash, _ = hash.Password("timing-equalizer-value-not-a-credential")

// AuthService handles venue-user login, token refresh, logout and the password
// lifecycle (change, forgot, reset). Venue onboarding lives in VenueService.
type AuthService struct {
	venues   repository.VenueRepository
	users    repository.UserRepository
	roles    repository.RoleRepository
	sessions repository.SessionRepository
	resets   repository.PasswordResetRepository
	notifier notification.Notifier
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
	notifier notification.Notifier,
	jwtMgr *jwt.Manager,
	cfg *config.Config,
) *AuthService {
	return &AuthService{
		venues: venues, users: users, roles: roles, sessions: sessions,
		resets: resets, notifier: notifier, jwt: jwtMgr, cfg: cfg,
	}
}

// AuthResult carries issued tokens and the authenticated principal.
type AuthResult struct {
	AccessToken        string        `json:"access_token"`
	RefreshToken       string        `json:"refresh_token"`
	ExpiresIn          int           `json:"expires_in"` // access token lifetime, seconds
	MustChangePassword bool          `json:"must_change_password"`
	User               *domain.User  `json:"user"`
	Venue              *domain.Venue `json:"venue"`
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
	if user.Status == domain.UserDisabled || user.Status == domain.UserDeleted {
		return nil, domain.ErrForbidden
	}
	if !hash.Compare(user.PasswordHash, password) {
		locked, ferr := recordFailure(ctx, s.users, user.ID, s.cfg.Auth.MaxFailedLogins, s.cfg.Auth.LockDuration)
		if locked && ferr == nil {
			return nil, domain.ErrAccountLocked
		}
		return nil, domain.ErrInvalidCreds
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
	if !hash.Compare(user.PasswordHash, oldPassword) {
		return domain.ErrInvalidCreds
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

// ForgotPassword issues a reset token and emails it. To avoid leaking which
// emails exist, it always returns nil regardless of whether the user was found.
func (s *AuthService) ForgotPassword(ctx context.Context, venueSlug, email string) error {
	venue, err := s.venues.GetBySlug(ctx, venueSlug)
	if err != nil {
		return nil
	}
	user, err := s.users.GetByEmail(ctx, venue.ID, email)
	if err != nil {
		return nil
	}
	raw, err := secret.Token(32)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := s.resets.Create(ctx, &domain.PasswordResetToken{
		ID:        uuid.New(),
		UserID:    user.ID,
		TokenHash: hashToken(raw),
		ExpiresAt: now.Add(s.cfg.Auth.ResetTokenTTL),
		CreatedAt: now,
	}); err != nil {
		return err
	}
	link := fmt.Sprintf("%s/reset-password?token=%s", s.cfg.Auth.AppBaseURL, raw)
	body := fmt.Sprintf(
		"<p>A password reset was requested for your %s account.</p>"+
			"<p><a href=\"%s\">Reset your password</a> — this link expires in %s.</p>"+
			"<p>If you did not request this, you can ignore this email.</p>",
		venue.Name, link, s.cfg.Auth.ResetTokenTTL)
	if s.notifier != nil {
		vid := venue.ID
		uid := user.ID
		_ = s.notifier.Notify(ctx, notification.Request{
			VenueID:  &vid,
			UserID:   &uid,
			Channels: []domain.NotificationChannel{domain.ChannelEmail},
			Email:    user.Email,
			Subject:  "Reset your password",
			Body:     body,
			Template: "password_reset",
		})
	}
	return nil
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
	_ = s.resets.MarkUsed(ctx, tok.ID)
	_ = s.resets.DeleteForUser(ctx, tok.UserID)
	return s.sessions.RevokeAllForUser(ctx, tok.UserID)
}

// --- helpers ---

// issue creates a session and returns a fresh token pair.
func (s *AuthService) issue(ctx context.Context, user *domain.User, venue *domain.Venue, ua, ip string) (*AuthResult, error) {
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
