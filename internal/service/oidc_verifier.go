package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	oidc "github.com/coreos/go-oidc/v3/oidc"

	"github.com/Elissa-DI/tavola/config"
)

// flexBool decodes a JSON boolean that a provider may encode as a real bool or
// as the string "true"/"false" — Apple sends email_verified as a string.
type flexBool bool

func (b *flexBool) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true", `"true"`:
		*b = true
	case "false", `"false"`, "null", `""`:
		*b = false
	default:
		var v bool
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*b = flexBool(v)
	}
	return nil
}

// Provider issuer URLs (OIDC discovery roots).
const (
	googleIssuer = "https://accounts.google.com"
	appleIssuer  = "https://appleid.apple.com"
)

// oidcVerifier is the production IDTokenVerifier. It verifies signature, issuer,
// audience and expiry against each provider's published JWKS. Providers are
// discovered lazily on first use (and cached) so startup does not depend on
// network reachability, and so an unconfigured provider costs nothing.
type oidcVerifier struct {
	cfg *config.Config

	mu        sync.Mutex
	verifiers map[string]*oidc.IDTokenVerifier
}

// NewOIDCVerifier builds a verifier for the configured providers.
func NewOIDCVerifier(cfg *config.Config) IDTokenVerifier {
	return &oidcVerifier{cfg: cfg, verifiers: map[string]*oidc.IDTokenVerifier{}}
}

func (v *oidcVerifier) audAndIssuer(provider string) (clientID, issuer string, err error) {
	switch provider {
	case ProviderGoogle:
		return v.cfg.OAuth.GoogleClientID, googleIssuer, nil
	case ProviderApple:
		return v.cfg.OAuth.AppleClientID, appleIssuer, nil
	default:
		return "", "", fmt.Errorf("oidc: unknown provider %q", provider)
	}
}

// verifierFor returns (building if needed) the cached verifier for a provider.
func (v *oidcVerifier) verifierFor(ctx context.Context, provider string) (*oidc.IDTokenVerifier, error) {
	clientID, issuer, err := v.audAndIssuer(provider)
	if err != nil {
		return nil, err
	}
	if clientID == "" {
		return nil, fmt.Errorf("oidc: provider %q is not configured", provider)
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	if ver, ok := v.verifiers[provider]; ok {
		return ver, nil
	}
	prov, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc: provider discovery failed for %q: %w", provider, err)
	}
	ver := prov.Verifier(&oidc.Config{ClientID: clientID})
	v.verifiers[provider] = ver
	return ver, nil
}

// Verify checks the raw ID token and returns its identity claims.
func (v *oidcVerifier) Verify(ctx context.Context, provider, rawIDToken string) (*OIDCClaims, error) {
	ver, err := v.verifierFor(ctx, provider)
	if err != nil {
		return nil, err
	}
	tok, err := ver.Verify(ctx, rawIDToken)
	if err != nil {
		return nil, err
	}
	var c struct {
		Email         string   `json:"email"`
		EmailVerified flexBool `json:"email_verified"`
	}
	if err := tok.Claims(&c); err != nil {
		return nil, err
	}
	return &OIDCClaims{Subject: tok.Subject, Email: c.Email, EmailVerified: bool(c.EmailVerified)}, nil
}
