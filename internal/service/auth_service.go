// Package service holds business logic. Services depend on repository
// interfaces and domain types only — never on a concrete database package.
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
	"github.com/Elissa-DI/tavola/pkg/jwt"
)

// AuthService handles venue onboarding, login, token refresh and logout.
type AuthService struct {
	venues   repository.VenueRepository
	users    repository.UserRepository
	roles    repository.RoleRepository
	sessions repository.SessionRepository
	tx       repository.Tx
	jwt      *jwt.Manager
	cfg      *config.Config
}

// NewAuthService constructs an AuthService.
func NewAuthService(
	venues repository.VenueRepository,
	users repository.UserRepository,
	roles repository.RoleRepository,
	sessions repository.SessionRepository,
	tx repository.Tx,
	jwtMgr *jwt.Manager,
	cfg *config.Config,
) *AuthService {
	return &AuthService{venues: venues, users: users, roles: roles, sessions: sessions, tx: tx, jwt: jwtMgr, cfg: cfg}
}

// RegisterInput is the data to onboard a new venue and its owner.
type RegisterInput struct {
	VenueName string
	VenueType domain.VenueType
	Email     string
	Password  string
	FirstName string
	LastName  string
	UserAgent string
	IP        string
}

// AuthResult carries issued tokens and the authenticated principal.
type AuthResult struct {
	AccessToken  string        `json:"access_token"`
	RefreshToken string        `json:"refresh_token"`
	ExpiresIn    int           `json:"expires_in"` // access token lifetime, seconds
	User         *domain.User  `json:"user"`
	Venue        *domain.Venue `json:"venue"`
}

// Register creates a venue, its default roles and an Owner user atomically,
// then issues a session and tokens.
func (s *AuthService) Register(ctx context.Context, in RegisterInput) (*AuthResult, error) {
	if len(in.Password) < 8 {
		return nil, fmt.Errorf("%w: password must be at least 8 characters", domain.ErrInvalidInput)
	}
	if in.VenueType == "" {
		in.VenueType = domain.VenueRestaurant
	}
	pwHash, err := hash.Password(in.Password)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	venue := &domain.Venue{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		Name:       in.VenueName,
		Type:       in.VenueType,
		Deployment: domain.DeploymentPooled,
		Status:     domain.VenueActive,
		Modules:    defaultModules(),
	}
	user := &domain.User{
		BaseEntity:   domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:      venue.ID,
		Email:        strings.ToLower(strings.TrimSpace(in.Email)),
		PasswordHash: pwHash,
		FirstName:    in.FirstName,
		LastName:     in.LastName,
		Status:       domain.UserActive,
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		venue.Slug, err = s.uniqueSlug(ctx, in.VenueName)
		if err != nil {
			return err
		}
		if err := s.venues.Create(ctx, venue); err != nil {
			return err
		}
		if err := s.users.Create(ctx, user); err != nil {
			return err
		}
		ownerRoleID, err := s.seedDefaultRoles(ctx, venue.ID)
		if err != nil {
			return err
		}
		return s.roles.AssignToUser(ctx, user.ID, ownerRoleID)
	})
	if err != nil {
		return nil, err
	}

	return s.issue(ctx, user, venue, in.UserAgent, in.IP)
}

// Login authenticates a user within a venue (by slug) and issues tokens.
func (s *AuthService) Login(ctx context.Context, venueSlug, email, password, ua, ip string) (*AuthResult, error) {
	venue, err := s.venues.GetBySlug(ctx, venueSlug)
	if err != nil {
		return nil, domain.ErrInvalidCreds // don't reveal whether the venue exists
	}
	user, err := s.users.GetByEmail(ctx, venue.ID, email)
	if err != nil || !hash.Compare(user.PasswordHash, password) {
		return nil, domain.ErrInvalidCreds
	}
	if user.Status != domain.UserActive {
		return nil, domain.ErrForbidden
	}
	return s.issue(ctx, user, venue, ua, ip)
}

// Refresh validates a refresh token, rotates the session and issues new tokens.
func (s *AuthService) Refresh(ctx context.Context, refreshToken, ua, ip string) (*AuthResult, error) {
	claims, err := s.jwt.Validate(refreshToken)
	if err != nil || claims.Type != jwt.RefreshToken {
		return nil, domain.ErrUnauthorized
	}
	sess, err := s.sessions.GetByID(ctx, claims.SessionID)
	if err != nil || !sess.IsActive() || sess.RefreshTokenHash != hashToken(refreshToken) {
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
		Roles: roles, Perms: perms, Type: jwt.AccessToken,
	})
	if err != nil {
		return nil, err
	}
	return &AuthResult{
		AccessToken: access, RefreshToken: newRefresh,
		ExpiresIn: int(s.cfg.JWT.AccessTTL.Seconds()), User: user, Venue: venue,
	}, nil
}

// Logout revokes the session behind the given id.
func (s *AuthService) Logout(ctx context.Context, sessionID uuid.UUID) error {
	return s.sessions.Revoke(ctx, sessionID)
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
		Roles: roles, Perms: perms, Type: jwt.AccessToken,
	})
	if err != nil {
		return nil, err
	}
	return &AuthResult{
		AccessToken: access, RefreshToken: refresh,
		ExpiresIn: int(s.cfg.JWT.AccessTTL.Seconds()), User: user, Venue: venue,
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

// seedDefaultRoles creates the default roles for a venue and returns the Owner
// role id.
func (s *AuthService) seedDefaultRoles(ctx context.Context, venueID uuid.UUID) (uuid.UUID, error) {
	var ownerID uuid.UUID
	now := time.Now().UTC()
	for _, def := range domain.DefaultRoles {
		role := &domain.Role{
			BaseEntity:  domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
			VenueID:     venueID,
			Name:        def.Name,
			Description: def.Description,
			IsSystem:    true,
		}
		if err := s.roles.Create(ctx, role); err != nil {
			return uuid.Nil, err
		}
		perms := def.Permissions
		if def.Name == "Owner" {
			perms = domain.AllPermissionCodes()
		}
		if err := s.roles.SetPermissions(ctx, role.ID, perms); err != nil {
			return uuid.Nil, err
		}
		if def.Name == "Owner" {
			ownerID = role.ID
		}
	}
	return ownerID, nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// uniqueSlug derives a URL slug from name and ensures it is unique.
func (s *AuthService) uniqueSlug(ctx context.Context, name string) (string, error) {
	base := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "venue"
	}
	slug := base
	for i := 2; ; i++ {
		_, err := s.venues.GetBySlug(ctx, slug)
		if errors.Is(err, domain.ErrNotFound) {
			return slug, nil
		}
		if err != nil {
			return "", err
		}
		slug = fmt.Sprintf("%s-%d", base, i)
		if i > 1000 {
			return fmt.Sprintf("%s-%s", base, uuid.NewString()[:8]), nil
		}
	}
}

func defaultModules() map[domain.Module]bool {
	m := map[domain.Module]bool{}
	for _, mod := range domain.ToggleableModules {
		m[mod] = false
	}
	// Reasonable starting defaults: reviews and staff on, the rest opt-in.
	m[domain.ModuleReviews] = true
	m[domain.ModuleStaff] = true
	return m
}

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}
