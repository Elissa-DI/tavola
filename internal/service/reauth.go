package service

import (
	"context"
	"strings"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
)

// Reauthenticator makes a signed-in user prove who they are again before a
// sensitive change. Mistakes count towards the same lock as failed sign-ins, so
// a stolen session cannot be used to guess the password.
type Reauthenticator struct {
	users repository.UserRepository
	mfa   MFAVerifier // nil when MFA is not configured
	cfg   *config.Config
}

// NewReauthenticator constructs a Reauthenticator.
func NewReauthenticator(users repository.UserRepository, mfa MFAVerifier, cfg *config.Config) *Reauthenticator {
	return &Reauthenticator{users: users, mfa: mfa, cfg: cfg}
}

// Password checks the current password only.
func (r *Reauthenticator) Password(ctx context.Context, user *domain.User, password string) error {
	if err := r.checkPassword(ctx, user, password); err != nil {
		return err
	}
	return r.users.ResetLoginState(ctx, user.ID)
}

// PasswordAndMFA checks the password and, when the account has MFA on, a code
// from the authenticator app or a recovery code.
func (r *Reauthenticator) PasswordAndMFA(ctx context.Context, user *domain.User, password, code string) error {
	if err := r.checkPassword(ctx, user, password); err != nil {
		return err
	}
	if user.MFAEnabled {
		if strings.TrimSpace(code) == "" {
			return domain.ErrMFARequired
		}
		if r.mfa == nil {
			return domain.ErrMFANotEnabled // cannot be checked, so refuse
		}
		ok, err := r.mfa.VerifyCode(ctx, user, code)
		if err != nil {
			return err
		}
		if !ok {
			return r.fail(ctx, user, domain.ErrMFAInvalid)
		}
	}
	return r.users.ResetLoginState(ctx, user.ID)
}

func (r *Reauthenticator) checkPassword(ctx context.Context, user *domain.User, password string) error {
	if user.IsLocked() {
		return domain.ErrAccountLocked
	}
	if !user.HasUsablePassword() {
		return domain.ErrPasswordNotSet
	}
	if !hash.Compare(user.PasswordHash, password) {
		return r.fail(ctx, user, domain.ErrWrongPassword)
	}
	return nil
}

// fail counts the mistake and reports the lock once it is reached.
func (r *Reauthenticator) fail(ctx context.Context, user *domain.User, reason error) error {
	locked, err := recordFailure(ctx, r.users, user.ID, r.cfg.Auth.MaxFailedLogins, r.cfg.Auth.LockDuration)
	if locked && err == nil {
		return domain.ErrAccountLocked
	}
	return reason
}
