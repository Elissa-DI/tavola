package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
	"github.com/Elissa-DI/tavola/pkg/jwt"
)

// PlatformAuthService authenticates Tavola platform super-admins. It mirrors the
// venue AuthService (lockout, forced password change, refresh rotation with
// reuse detection, revocation) but against the isolated platform tables.
type PlatformAuthService struct {
	admins   repository.PlatformAdminRepository
	sessions repository.PlatformSessionRepository
	jwt      *jwt.Manager
	cfg      *config.Config
}

// NewPlatformAuthService constructs a PlatformAuthService.
func NewPlatformAuthService(
	admins repository.PlatformAdminRepository,
	sessions repository.PlatformSessionRepository,
	jwtMgr *jwt.Manager,
	cfg *config.Config,
) *PlatformAuthService {
	return &PlatformAuthService{admins: admins, sessions: sessions, jwt: jwtMgr, cfg: cfg}
}

// PlatformAuthResult carries issued tokens and the authenticated admin.
type PlatformAuthResult struct {
	AccessToken        string                `json:"access_token"`
	RefreshToken       string                `json:"refresh_token"`
	ExpiresIn          int                   `json:"expires_in"`
	MustChangePassword bool                  `json:"must_change_password"`
	Admin              *domain.PlatformAdmin `json:"admin"`
}

// Bootstrap creates the first platform admin from configuration if none exists.
// The created account must change its password on first login. It is a no-op if
// any admin already exists or no bootstrap password is configured.
func (s *PlatformAuthService) Bootstrap(ctx context.Context) error {
	if s.cfg.Platform.BootstrapPassword == "" {
		return nil
	}
	n, err := s.admins.CountActive(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	pwHash, err := hash.Password(s.cfg.Platform.BootstrapPassword)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	admin := &domain.PlatformAdmin{
		ID:                 uuid.New(),
		Email:              strings.ToLower(strings.TrimSpace(s.cfg.Platform.BootstrapEmail)),
		PasswordHash:       pwHash,
		Name:               s.cfg.Platform.BootstrapName,
		Status:             domain.UserActive,
		MustChangePassword: true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.admins.Create(ctx, admin); err != nil {
		return err
	}
	log.Warn().Str("email", admin.Email).Msg("bootstrapped platform admin — change its password on first login")
	return nil
}

// Login authenticates a platform admin and issues platform-scoped tokens.
func (s *PlatformAuthService) Login(ctx context.Context, email, password, ua, ip string) (*PlatformAuthResult, error) {
	admin, err := s.admins.GetByEmail(ctx, email)
	if err != nil {
		_ = hash.Compare(dummyHash, password)
		return nil, domain.ErrInvalidCreds
	}
	if admin.IsLocked() {
		return nil, domain.ErrAccountLocked
	}
	if admin.Status != domain.UserActive {
		return nil, domain.ErrForbidden
	}
	if !hash.Compare(admin.PasswordHash, password) {
		locked, ferr := recordFailure(ctx, s.admins, admin.ID, s.cfg.Auth.MaxFailedLogins, s.cfg.Auth.LockDuration)
		if locked && ferr == nil {
			return nil, domain.ErrAccountLocked
		}
		return nil, domain.ErrInvalidCreds
	}
	_ = s.admins.ResetLoginState(ctx, admin.ID)
	return s.issue(ctx, admin, ua, ip)
}

// Refresh rotates a platform session, with reuse detection.
func (s *PlatformAuthService) Refresh(ctx context.Context, refreshToken, ua, ip string) (*PlatformAuthResult, error) {
	claims, err := s.jwt.Validate(refreshToken)
	if err != nil || claims.Type != jwt.RefreshToken || !claims.Platform {
		return nil, domain.ErrUnauthorized
	}
	sess, err := s.sessions.GetByID(ctx, claims.SessionID)
	if err != nil || !sess.IsActive() {
		return nil, domain.ErrUnauthorized
	}
	if sess.RefreshTokenHash != hashToken(refreshToken) {
		_ = s.sessions.Revoke(ctx, sess.ID)
		return nil, domain.ErrUnauthorized
	}
	admin, err := s.admins.GetByID(ctx, sess.AdminID)
	if err != nil || admin.Status != domain.UserActive {
		return nil, domain.ErrUnauthorized
	}
	newRefresh, err := s.jwt.Generate(jwt.Claims{
		UserID: admin.ID, SessionID: sess.ID, Platform: true, Type: jwt.RefreshToken,
	})
	if err != nil {
		return nil, err
	}
	if err := s.sessions.Rotate(ctx, sess.ID, hashToken(newRefresh), time.Now().Add(s.cfg.JWT.RefreshTTL)); err != nil {
		return nil, err
	}
	access, err := s.jwt.Generate(jwt.Claims{
		UserID: admin.ID, SessionID: sess.ID, Platform: true,
		MustChange: admin.MustChangePassword, Type: jwt.AccessToken,
	})
	if err != nil {
		return nil, err
	}
	return &PlatformAuthResult{
		AccessToken: access, RefreshToken: newRefresh,
		ExpiresIn:          int(s.cfg.JWT.AccessTTL.Seconds()),
		MustChangePassword: admin.MustChangePassword, Admin: admin,
	}, nil
}

// Logout revokes the current platform session.
func (s *PlatformAuthService) Logout(ctx context.Context, sessionID uuid.UUID) error {
	return s.sessions.Revoke(ctx, sessionID)
}

// ChangePassword updates a platform admin's password and revokes all sessions.
func (s *PlatformAuthService) ChangePassword(ctx context.Context, adminID uuid.UUID, oldPassword, newPassword string) error {
	if !validatePasswordStrength(newPassword) {
		return fmt.Errorf("%w: password must be 8-200 characters", domain.ErrInvalidInput)
	}
	admin, err := s.admins.GetByID(ctx, adminID)
	if err != nil {
		return err
	}
	if !hash.Compare(admin.PasswordHash, oldPassword) {
		return domain.ErrWrongPassword
	}
	pwHash, err := hash.Password(newPassword)
	if err != nil {
		return err
	}
	if err := s.admins.SetPassword(ctx, adminID, pwHash, false); err != nil {
		return err
	}
	return s.sessions.RevokeAllForAdmin(ctx, adminID)
}

func (s *PlatformAuthService) issue(ctx context.Context, admin *domain.PlatformAdmin, ua, ip string) (*PlatformAuthResult, error) {
	sessionID := uuid.New()
	refresh, err := s.jwt.Generate(jwt.Claims{
		UserID: admin.ID, SessionID: sessionID, Platform: true, Type: jwt.RefreshToken,
	})
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if err := s.sessions.Create(ctx, &domain.PlatformSession{
		ID: sessionID, AdminID: admin.ID, RefreshTokenHash: hashToken(refresh),
		UserAgent: ua, IP: ip, ExpiresAt: now.Add(s.cfg.JWT.RefreshTTL), CreatedAt: now,
	}); err != nil {
		return nil, err
	}
	access, err := s.jwt.Generate(jwt.Claims{
		UserID: admin.ID, SessionID: sessionID, Platform: true,
		MustChange: admin.MustChangePassword, Type: jwt.AccessToken,
	})
	if err != nil {
		return nil, err
	}
	return &PlatformAuthResult{
		AccessToken: access, RefreshToken: refresh,
		ExpiresIn:          int(s.cfg.JWT.AccessTTL.Seconds()),
		MustChangePassword: admin.MustChangePassword, Admin: admin,
	}, nil
}
