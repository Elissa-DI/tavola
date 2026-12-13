package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

// generateTOTP creates a new TOTP secret and its otpauth:// provisioning URL for
// the given issuer and account label (shown in the authenticator app).
func generateTOTP(issuer, account string) (secret, url string, err error) {
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      issuer,
		AccountName: account,
		Period:      30,
		Digits:      otp.DigitsSix,
		Algorithm:   otp.AlgorithmSHA1,
	})
	if err != nil {
		return "", "", err
	}
	return key.Secret(), key.URL(), nil
}

// validateTOTP checks a 6-digit code against a base32 secret, allowing one
// period of clock drift either way.
func validateTOTP(code, secret string) bool {
	ok, err := totp.ValidateCustom(code, secret, time.Now().UTC(), totp.ValidateOpts{
		Period:    30,
		Skew:      1,
		Digits:    otp.DigitsSix,
		Algorithm: otp.AlgorithmSHA1,
	})
	return err == nil && ok
}

// generateRecoveryCodes returns n human-friendly one-time codes (plaintext) and
// their hashes for storage. Codes are shown to the user exactly once.
func generateRecoveryCodes(n int) (plain []string, hashes []string, err error) {
	for i := 0; i < n; i++ {
		c, err := recoveryCode()
		if err != nil {
			return nil, nil, err
		}
		plain = append(plain, c)
		hashes = append(hashes, hashCode(c))
	}
	return plain, hashes, nil
}

// recoveryCode returns a code like "4f3a-9c1b-2e7d" from an unambiguous alphabet.
func recoveryCode() (string, error) {
	const alphabet = "abcdefghijkmnpqrstuvwxyz23456789"
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, 0, 14)
	for i, v := range b {
		if i == 4 || i == 8 {
			out = append(out, '-')
		}
		out = append(out, alphabet[int(v)%len(alphabet)])
	}
	return string(out), nil
}

// hashCode hashes a recovery code for storage (codes are high-entropy, so a fast
// hash is acceptable and avoids bcrypt's length limits).
func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func mustLabel(brand, email string) string { return fmt.Sprintf("%s (%s)", brand, email) }
