package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
)

type reauthUsers struct {
	repository.UserRepository
	user *domain.User
}

func (r *reauthUsers) RecordLoginFailure(context.Context, uuid.UUID) (int, error) {
	r.user.FailedLoginCount++
	return r.user.FailedLoginCount, nil
}

func (r *reauthUsers) ResetLoginState(context.Context, uuid.UUID) error {
	r.user.FailedLoginCount, r.user.LockedUntil = 0, nil
	return nil
}

func (r *reauthUsers) Lock(_ context.Context, _ uuid.UUID, until time.Time) error {
	r.user.LockedUntil = &until
	return nil
}

type fixedMFA string

func (f fixedMFA) VerifyCode(_ context.Context, _ *domain.User, code string) (bool, error) {
	return code == string(f), nil
}

func TestReauthenticate(t *testing.T) {
	pw, err := hash.Password("Correct@12345")
	if err != nil {
		t.Fatal(err)
	}
	user := &domain.User{PasswordHash: pw, MFAEnabled: true}
	cfg := &config.Config{Auth: config.AuthConfig{MaxFailedLogins: 3, LockDuration: time.Minute}}
	r := NewReauthenticator(&reauthUsers{user: user}, fixedMFA("123456"), cfg)
	ctx := context.Background()
	check := func(step, password, code string, want error, failures int) {
		t.Helper()
		if got := r.PasswordAndMFA(ctx, user, password, code); !errors.Is(got, want) {
			t.Fatalf("%s: got %v, want %v", step, got, want)
		}
		if user.FailedLoginCount != failures {
			t.Fatalf("%s: %d failures, want %d", step, user.FailedLoginCount, failures)
		}
	}

	check("missing code is not a guess", "Correct@12345", "", domain.ErrMFARequired, 0)
	check("wrong password", "nope", "123456", domain.ErrWrongPassword, 1)
	check("wrong code", "Correct@12345", "000000", domain.ErrMFAInvalid, 2)
	check("right answer clears the count", "Correct@12345", "123456", nil, 0)
	check("first", "nope", "", domain.ErrWrongPassword, 1)
	check("second", "nope", "", domain.ErrWrongPassword, 2)
	check("third locks", "nope", "", domain.ErrAccountLocked, 3)
	check("locked even with the right answer", "Correct@12345", "123456", domain.ErrAccountLocked, 3)

	invited := &domain.User{PasswordHash: pw, MustChangePassword: true}
	if err := r.Password(ctx, invited, "Correct@12345"); !errors.Is(err, domain.ErrPasswordNotSet) {
		t.Fatalf("no password yet: got %v", err)
	}
}
