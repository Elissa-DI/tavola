package service

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/crypto"
)

const recoveryCodeCount = 10

// MFAService manages TOTP multi-factor enrollment and verification. TOTP seeds
// are stored encrypted at rest; recovery codes are stored hashed.
type MFAService struct {
	users    repository.UserRepository
	recovery repository.MFARecoveryRepository
	cipher   *crypto.Cipher
	cfg      *config.Config
	reauth   *Reauthenticator
}

// NewMFAService constructs an MFAService.
func NewMFAService(users repository.UserRepository, recovery repository.MFARecoveryRepository, cipher *crypto.Cipher, cfg *config.Config) *MFAService {
	return &MFAService{
		users: users, recovery: recovery, cipher: cipher, cfg: cfg,
		reauth: NewReauthenticator(users, nil, cfg), // these actions check the password only
	}
}

var _ MFAVerifier = (*MFAService)(nil)

// SetupResult is returned when enrollment begins.
type SetupResult struct {
	Secret      string `json:"secret"`       // base32 seed (for manual entry)
	OtpauthURL  string `json:"otpauth_url"`  // for QR code generation on the client
	AlreadyDone bool   `json:"already_done"` // true if MFA is already active
}

// Setup begins TOTP enrollment: it generates and stores (encrypted) a new seed,
// leaving MFA inactive until Confirm succeeds. Returns the seed + otpauth URL.
func (s *MFAService) Setup(ctx context.Context, venueID, userID uuid.UUID) (*SetupResult, error) {
	user, err := s.users.GetByID(ctx, venueID, userID)
	if err != nil {
		return nil, err
	}
	if user.MFAEnabled {
		return &SetupResult{AlreadyDone: true}, domain.ErrMFAAlreadyEnabled
	}
	secret, url, err := generateTOTP(s.cfg.Email.BrandName, mustLabel(s.cfg.Email.BrandName, user.Email))
	if err != nil {
		return nil, err
	}
	enc, err := s.cipher.Encrypt(secret)
	if err != nil {
		return nil, err
	}
	if err := s.users.SetMFASecret(ctx, userID, enc); err != nil {
		return nil, err
	}
	return &SetupResult{Secret: secret, OtpauthURL: url}, nil
}

// Confirm verifies the first code, activates MFA, and returns fresh recovery
// codes (shown to the user exactly once).
func (s *MFAService) Confirm(ctx context.Context, venueID, userID uuid.UUID, code string) ([]string, error) {
	user, err := s.users.GetByID(ctx, venueID, userID)
	if err != nil {
		return nil, err
	}
	if user.MFAEnabled {
		return nil, domain.ErrMFAAlreadyEnabled
	}
	if user.MFASecretEnc == "" {
		return nil, domain.ErrMFANotEnabled // setup not started
	}
	secret, err := s.cipher.Decrypt(user.MFASecretEnc)
	if err != nil {
		return nil, err
	}
	if !validateTOTP(strings.TrimSpace(code), secret) {
		return nil, domain.ErrMFAInvalid
	}
	plain, hashes, err := generateRecoveryCodes(recoveryCodeCount)
	if err != nil {
		return nil, err
	}
	if err := s.recovery.ReplaceForUser(ctx, userID, hashes); err != nil {
		return nil, err
	}
	if err := s.users.SetMFAEnabled(ctx, userID, true); err != nil {
		return nil, err
	}
	return plain, nil
}

// Disable turns MFA off after re-authentication (current password required).
func (s *MFAService) Disable(ctx context.Context, venueID, userID uuid.UUID, password string) error {
	user, err := s.users.GetByID(ctx, venueID, userID)
	if err != nil {
		return err
	}
	if !user.MFAEnabled {
		return domain.ErrMFANotEnabled
	}
	if err := s.reauth.Password(ctx, user, password); err != nil {
		return err
	}
	if err := s.users.SetMFAEnabled(ctx, userID, false); err != nil {
		return err
	}
	return s.recovery.DeleteForUser(ctx, userID)
}

// RegenerateRecoveryCodes issues a fresh set after re-authentication.
func (s *MFAService) RegenerateRecoveryCodes(ctx context.Context, venueID, userID uuid.UUID, password string) ([]string, error) {
	user, err := s.users.GetByID(ctx, venueID, userID)
	if err != nil {
		return nil, err
	}
	if !user.MFAEnabled {
		return nil, domain.ErrMFANotEnabled
	}
	if err := s.reauth.Password(ctx, user, password); err != nil {
		return nil, err
	}
	plain, hashes, err := generateRecoveryCodes(recoveryCodeCount)
	if err != nil {
		return nil, err
	}
	if err := s.recovery.ReplaceForUser(ctx, userID, hashes); err != nil {
		return nil, err
	}
	return plain, nil
}

// Status reports enrollment state and remaining recovery codes.
func (s *MFAService) Status(ctx context.Context, venueID, userID uuid.UUID) (map[string]any, error) {
	user, err := s.users.GetByID(ctx, venueID, userID)
	if err != nil {
		return nil, err
	}
	remaining := 0
	if user.MFAEnabled {
		remaining, _ = s.recovery.CountActive(ctx, userID)
	}
	return map[string]any{
		"enabled":            user.MFAEnabled,
		"recovery_remaining": remaining,
	}, nil
}

// VerifyCode checks a login-time factor: a TOTP code, or (as a fallback) a
// one-time recovery code, which is consumed on use. Satisfies MFAVerifier.
func (s *MFAService) VerifyCode(ctx context.Context, user *domain.User, code string) (bool, error) {
	code = strings.TrimSpace(code)
	if !user.MFAEnabled || user.MFASecretEnc == "" {
		return false, domain.ErrMFANotEnabled
	}
	secret, err := s.cipher.Decrypt(user.MFASecretEnc)
	if err != nil {
		return false, err
	}
	if validateTOTP(code, secret) {
		return true, nil
	}
	// Fall back to a recovery code (contains a '-'; TOTP never does).
	if strings.Contains(code, "-") {
		return s.recovery.ConsumeByHash(ctx, user.ID, hashCode(code))
	}
	return false, nil
}
