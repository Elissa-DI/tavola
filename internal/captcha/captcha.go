// Package captcha abstracts captcha verification behind a small interface so the
// auth layer can require a challenge without knowing the provider. A real
// provider (Cloudflare Turnstile, reCAPTCHA, hCaptcha) is swapped in by
// implementing Verifier; the development verifier accepts any non-empty token.
package captcha

import (
	"context"

	"github.com/rs/zerolog/log"
)

// Verifier checks a captcha response token produced by the frontend widget.
type Verifier interface {
	// Verify reports whether token is a valid, unused captcha solution. remoteIP
	// is optional and passed to providers that bind a solution to an IP.
	Verify(ctx context.Context, token, remoteIP string) (bool, error)
}

// DevVerifier accepts any non-empty token. For development only; it logs a
// warning so it is never silently trusted in production.
type DevVerifier struct{}

// NewDevVerifier constructs a DevVerifier.
func NewDevVerifier() *DevVerifier { return &DevVerifier{} }

// Verify accepts any non-empty token.
func (DevVerifier) Verify(_ context.Context, token, _ string) (bool, error) {
	if token == "" {
		return false, nil
	}
	log.Warn().Msg("captcha: DevVerifier in use — any non-empty token is accepted; do not use in production")
	return true, nil
}
