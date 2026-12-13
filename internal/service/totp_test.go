package service

import (
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

func TestTOTPGenerateAndValidate(t *testing.T) {
	secret, url, err := generateTOTP("Tavola", mustLabel("Tavola", "chef@example.com"))
	if err != nil {
		t.Fatalf("generateTOTP: %v", err)
	}
	if secret == "" || !strings.HasPrefix(url, "otpauth://totp/") {
		t.Fatalf("unexpected secret/url: %q %q", secret, url)
	}

	code, err := totp.GenerateCode(secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	if !validateTOTP(code, secret) {
		t.Fatal("valid code rejected")
	}
	if validateTOTP("000000", secret) && code != "000000" {
		t.Fatal("expected a wrong code to be rejected")
	}
}

func TestTOTPValidateRejectsStaleCode(t *testing.T) {
	secret, _, err := generateTOTP("Tavola", "x@example.com")
	if err != nil {
		t.Fatalf("generateTOTP: %v", err)
	}
	// A code from well outside the skew window must not validate.
	old, err := totp.GenerateCodeCustom(secret, time.Now().UTC().Add(-5*time.Minute), totp.ValidateOpts{
		Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatalf("GenerateCodeCustom: %v", err)
	}
	if validateTOTP(old, secret) {
		t.Fatal("stale code should be rejected")
	}
}

func TestGenerateRecoveryCodes(t *testing.T) {
	plain, hashes, err := generateRecoveryCodes(10)
	if err != nil {
		t.Fatalf("generateRecoveryCodes: %v", err)
	}
	if len(plain) != 10 || len(hashes) != 10 {
		t.Fatalf("want 10 codes, got %d/%d", len(plain), len(hashes))
	}
	seen := map[string]bool{}
	for i, c := range plain {
		if strings.Count(c, "-") != 2 {
			t.Fatalf("code %q not in xxxx-xxxx-xxxx form", c)
		}
		if seen[c] {
			t.Fatalf("duplicate recovery code %q", c)
		}
		seen[c] = true
		if hashCode(c) != hashes[i] {
			t.Fatalf("hash mismatch for code %d", i)
		}
		if strings.Contains(hashes[i], "-") {
			t.Fatal("hash should not look like a recovery code")
		}
	}
}
