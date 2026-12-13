package service

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// Supported federated providers.
const (
	ProviderGoogle = "google"
	ProviderApple  = "apple"
)

// OIDCClaims are the verified identity claims extracted from a provider ID token.
type OIDCClaims struct {
	Subject       string // stable provider user id (the 'sub' claim)
	Email         string
	EmailVerified bool
}

// IDTokenVerifier validates a provider-minted ID token and returns its claims.
// The concrete implementation (oidcVerifier) checks signature, issuer, audience
// and expiry via the provider's published keys; tests supply a stub.
type IDTokenVerifier interface {
	Verify(ctx context.Context, provider, rawIDToken string) (*OIDCClaims, error)
}

// OAuthService handles "Sign in with Google/Apple" for venue staff. It never
// auto-provisions: a provider identity signs in only if it maps — by a prior
// link or by a verified email — to an existing user of the target venue. This
// matches the admin-created account model (no public self-registration).
type OAuthService struct {
	users      repository.UserRepository
	venues     repository.VenueRepository
	identities repository.UserIdentityRepository
	verifier   IDTokenVerifier
	auth       *AuthService
}

// NewOAuthService constructs an OAuthService.
func NewOAuthService(
	users repository.UserRepository,
	venues repository.VenueRepository,
	identities repository.UserIdentityRepository,
	verifier IDTokenVerifier,
	auth *AuthService,
) *OAuthService {
	return &OAuthService{users: users, venues: venues, identities: identities, verifier: verifier, auth: auth}
}

// SignIn verifies a provider ID token and completes a login against the venue.
// Resolution order: (1) an existing provider→user link, (2) a verified email
// matching a venue user, which is then linked for next time. Anything else is
// rejected without revealing whether the account exists.
func (s *OAuthService) SignIn(ctx context.Context, venueSlug, provider, rawIDToken, ua, ip string) (*AuthResult, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	claims, err := s.verifier.Verify(ctx, provider, rawIDToken)
	if err != nil || claims.Subject == "" {
		return nil, domain.ErrUnauthorized
	}
	venue, err := s.venues.GetBySlug(ctx, venueSlug)
	if err != nil {
		return nil, domain.ErrUnauthorized
	}

	// 1. Known identity → sign in that user (must belong to this venue).
	if link, err := s.identities.GetByProviderSubject(ctx, provider, claims.Subject); err == nil {
		user, err := s.users.GetByID(ctx, venue.ID, link.UserID)
		if err != nil {
			return nil, domain.ErrUnauthorized
		}
		if blocked(user) {
			return nil, domain.ErrForbidden
		}
		return s.auth.CompleteLogin(ctx, user, venue, ua, ip)
	}

	// 2. First time with this provider: map by a provider-verified email to an
	//    existing venue user, then link. No match → no account, no provisioning.
	if !claims.EmailVerified || claims.Email == "" {
		return nil, domain.ErrUnauthorized
	}
	user, err := s.users.GetByEmail(ctx, venue.ID, strings.ToLower(claims.Email))
	if err != nil {
		return nil, domain.ErrUnauthorized
	}
	if blocked(user) {
		return nil, domain.ErrForbidden
	}
	_ = s.identities.Create(ctx, &domain.UserIdentity{
		ID: uuid.New(), UserID: user.ID, Provider: provider,
		Subject: claims.Subject, Email: strings.ToLower(claims.Email),
	})
	// The provider asserts the address is verified, so trust it as proof of
	// mailbox control.
	_ = s.users.SetEmailVerified(ctx, user.ID)
	return s.auth.CompleteLogin(ctx, user, venue, ua, ip)
}

// Link attaches a provider identity to the already-authenticated user. It fails
// if the identity is already linked to a different account.
func (s *OAuthService) Link(ctx context.Context, venueID, userID uuid.UUID, provider, rawIDToken string) error {
	provider = strings.ToLower(strings.TrimSpace(provider))
	claims, err := s.verifier.Verify(ctx, provider, rawIDToken)
	if err != nil || claims.Subject == "" {
		return domain.ErrUnauthorized
	}
	if existing, err := s.identities.GetByProviderSubject(ctx, provider, claims.Subject); err == nil {
		if existing.UserID == userID {
			return nil // already linked to this user — idempotent
		}
		return domain.ErrIdentityLinked
	}
	return s.identities.Create(ctx, &domain.UserIdentity{
		ID: uuid.New(), UserID: userID, Provider: provider,
		Subject: claims.Subject, Email: strings.ToLower(claims.Email),
	})
}

// Unlink removes a provider link from the authenticated user.
func (s *OAuthService) Unlink(ctx context.Context, userID uuid.UUID, provider string) error {
	return s.identities.DeleteByProviderForUser(ctx, userID, strings.ToLower(strings.TrimSpace(provider)))
}

// List returns the user's linked providers.
func (s *OAuthService) List(ctx context.Context, userID uuid.UUID) ([]domain.UserIdentity, error) {
	return s.identities.ListByUser(ctx, userID)
}

// blocked reports whether a user account may not sign in.
func blocked(u *domain.User) bool {
	return u.Status == domain.UserDisabled || u.Status == domain.UserDeleted
}
