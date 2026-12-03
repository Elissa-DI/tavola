package service

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// lockoutStore is the subset of a credential repository needed to enforce the
// hard, DB-backed account lockout. Both UserRepository and
// PlatformAdminRepository satisfy it.
type lockoutStore interface {
	RecordLoginFailure(ctx context.Context, id uuid.UUID) (int, error)
	ResetLoginState(ctx context.Context, id uuid.UUID) error
	Lock(ctx context.Context, id uuid.UUID, until time.Time) error
}

// recordFailure increments the failed-login counter for an account and locks it
// once it reaches max. It returns whether the account is now locked. Counter
// and lock errors are non-fatal to the caller's decision (they still reject the
// login) but are returned for logging.
func recordFailure(ctx context.Context, store lockoutStore, id uuid.UUID, max int, lockFor time.Duration) (locked bool, err error) {
	count, err := store.RecordLoginFailure(ctx, id)
	if err != nil {
		return false, err
	}
	if max > 0 && count >= max {
		if lerr := store.Lock(ctx, id, time.Now().Add(lockFor)); lerr != nil {
			return true, lerr
		}
		return true, nil
	}
	return false, nil
}

// validatePasswordStrength enforces the minimum password policy. Kept here so
// every password-setting path (register-owner, change, reset, staff invite)
// shares one rule.
func validatePasswordStrength(pw string) bool {
	return len(pw) >= 8 && len(pw) <= 200
}
