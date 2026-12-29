package service

import (
	"context"
	"sync/atomic"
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

// Floors for the lockout setting, so it can never switch the lockout off.
const (
	minLockoutThreshold = 3
	minLockoutDuration  = time.Minute
)

type lockoutPolicy struct {
	threshold int           // 0: not overridden
	duration  time.Duration // 0: not overridden
}

// lockoutOverride is the platform setting, kept in memory so a sign-in attempt
// costs no extra query. Until it is set, callers' own values apply.
var lockoutOverride atomic.Pointer[lockoutPolicy]

// setLockoutOverride applies the platform's lockout setting. Zero leaves that
// part to the caller's configuration.
func setLockoutOverride(threshold int, duration time.Duration) {
	if threshold != 0 {
		threshold = max(threshold, minLockoutThreshold)
	}
	if duration != 0 {
		duration = max(duration, minLockoutDuration)
	}
	lockoutOverride.Store(&lockoutPolicy{threshold: threshold, duration: duration})
}

// effectiveLockout merges the setting over the configured values.
func effectiveLockout(threshold int, duration time.Duration) (int, time.Duration) {
	if o := lockoutOverride.Load(); o != nil {
		if o.threshold != 0 {
			threshold = o.threshold
		}
		if o.duration != 0 {
			duration = o.duration
		}
	}
	return threshold, duration
}

// recordFailure increments the failed-login counter for an account and locks it
// once it reaches max. It returns whether the account is now locked. Counter
// and lock errors are non-fatal to the caller's decision (they still reject the
// login) but are returned for logging.
func recordFailure(ctx context.Context, store lockoutStore, id uuid.UUID, max int, lockFor time.Duration) (locked bool, err error) {
	max, lockFor = effectiveLockout(max, lockFor)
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
