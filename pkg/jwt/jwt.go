// Package jwt wraps golang-jwt to issue and validate access/refresh tokens
// with typed claims.
package jwt

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// TokenType distinguishes access tokens from refresh tokens.
type TokenType string

const (
	AccessToken  TokenType = "access"
	RefreshToken TokenType = "refresh"
	// MFAToken is a short-lived token issued after the password step when MFA is
	// required; it is exchanged (with a valid code) for a real token pair.
	MFAToken TokenType = "mfa"
)

// ErrInvalidToken is returned when a token fails validation.
var ErrInvalidToken = errors.New("invalid token")

// Claims are the typed JWT claims used across the app. Access tokens carry the
// resolved roles and permissions so the auth middleware needs no per-request DB
// lookup; changes take effect on the next token refresh (short access TTL).
type Claims struct {
	UserID    uuid.UUID `json:"uid"`
	VenueID   uuid.UUID `json:"vid,omitempty"`
	SessionID uuid.UUID `json:"sid,omitempty"`
	Roles     []string  `json:"roles,omitempty"`
	Perms     []string  `json:"perms,omitempty"`
	Type      TokenType `json:"typ"`
	// Platform marks a platform super-admin token. Such tokens carry no venue,
	// roles or permissions; authorization is the platform flag itself.
	Platform bool `json:"plat,omitempty"`
	// MustChange is true while the principal still holds a temporary password and
	// must change it before using protected routes.
	MustChange bool `json:"chg,omitempty"`
	jwt.RegisteredClaims
}

// Manager issues and validates tokens.
type Manager struct {
	secret     []byte
	issuer     string
	accessTTL  time.Duration
	refreshTTL time.Duration
}

// NewManager constructs a token Manager.
func NewManager(secret, issuer string, accessTTL, refreshTTL time.Duration) *Manager {
	return &Manager{
		secret:     []byte(secret),
		issuer:     issuer,
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
	}
}

// Generate creates a signed token from the given claims. The caller sets
// UserID, VenueID, SessionID, Roles, Perms and Type; this method stamps the
// registered claims (issuer, subject, id, iat, exp) based on the token type.
func (m *Manager) Generate(c Claims) (string, error) {
	ttl := m.accessTTL
	switch c.Type {
	case RefreshToken:
		ttl = m.refreshTTL
		// Refresh tokens stay minimal: no roles/perms baked in.
		c.Roles, c.Perms = nil, nil
	case MFAToken:
		// Short window to complete the second factor.
		ttl = 5 * time.Minute
		c.Roles, c.Perms = nil, nil
	}
	now := time.Now()
	c.RegisteredClaims = jwt.RegisteredClaims{
		Issuer:    m.issuer,
		Subject:   c.UserID.String(),
		ID:        uuid.NewString(),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(m.secret)
}

// Validate parses and verifies a token, returning its claims.
func (m *Manager) Validate(tokenString string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return m.secret, nil
	})
	if err != nil || !token.Valid {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
