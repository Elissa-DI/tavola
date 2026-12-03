package email

import (
	"context"
	"os"
	"testing"
)

// TestSMTPLive sends a real email using SMTP settings from the environment.
// It is skipped unless SMTP_LIVE_TEST=1, so it never runs in CI by accident.
//
//	SMTP_LIVE_TEST=1 SMTP_HOST=smtp.gmail.com SMTP_PORT=587 \
//	SMTP_USER=you@gmail.com SMTP_PASSWORD=app-pw SMTP_TO=you@gmail.com \
//	go test ./internal/email -run TestSMTPLive -v
func TestSMTPLive(t *testing.T) {
	if os.Getenv("SMTP_LIVE_TEST") != "1" {
		t.Skip("set SMTP_LIVE_TEST=1 to run the live SMTP test")
	}
	to := os.Getenv("SMTP_TO")
	if to == "" {
		to = os.Getenv("SMTP_USER")
	}
	s := NewSMTPSender(
		os.Getenv("SMTP_HOST"),
		os.Getenv("SMTP_PORT"),
		os.Getenv("SMTP_USER"),
		os.Getenv("SMTP_PASSWORD"),
		os.Getenv("SMTP_USER"),
	)
	if err := s.Send(context.Background(), to, "Tavola SMTP test",
		"<p>If you can read this, Tavola SMTP delivery works.</p>"); err != nil {
		t.Fatalf("send failed: %v", err)
	}
	t.Logf("sent test email to %s", to)
}
