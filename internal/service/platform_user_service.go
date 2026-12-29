package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// maxUserLock is the longest lock an admin can set.
const maxUserLock = 365 * 24 * time.Hour

// PlatformUserService manages venue users from the platform console.
type PlatformUserService struct {
	users    repository.PlatformUserRepository
	accounts repository.UserRepository
	sessions repository.SessionRepository
	recovery repository.MFARecoveryRepository
	tx       repository.Tx
	inviter  *Inviter
}

// NewPlatformUserService constructs a PlatformUserService.
func NewPlatformUserService(
	users repository.PlatformUserRepository,
	accounts repository.UserRepository,
	sessions repository.SessionRepository,
	recovery repository.MFARecoveryRepository,
	tx repository.Tx,
	inviter *Inviter,
) *PlatformUserService {
	return &PlatformUserService{users: users, accounts: accounts, sessions: sessions, recovery: recovery, tx: tx, inviter: inviter}
}

// List returns one page of users across venues and the total that match.
func (s *PlatformUserService) List(ctx context.Context, f domain.PlatformUserFilter) ([]domain.PlatformUser, int, error) {
	return s.users.List(ctx, f)
}

// UserSummary feeds the stat cards and the role filter.
type UserSummary struct {
	domain.PlatformUserStats
	Roles []string `json:"roles"`
}

// Summary counts users by state and lists the role names in use.
func (s *PlatformUserService) Summary(ctx context.Context) (*UserSummary, error) {
	stats, err := s.users.Stats(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := s.users.RoleNames(ctx)
	if err != nil {
		return nil, err
	}
	return &UserSummary{PlatformUserStats: stats, Roles: roles}, nil
}

// Get returns one user, deleted ones included.
func (s *PlatformUserService) Get(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	return s.users.Get(ctx, id)
}

// Sessions returns the user's most recent sessions.
func (s *PlatformUserService) Sessions(ctx context.Context, id uuid.UUID) ([]SessionView, error) {
	if _, err := s.users.Get(ctx, id); err != nil {
		return nil, err
	}
	sessions, err := s.sessions.ListByUser(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]SessionView, 0, len(sessions))
	for i, sess := range sessions {
		if i == 50 {
			break
		}
		out = append(out, SessionView{Session: sess, Active: sess.IsActive()})
	}
	return out, nil
}

// UpdateName changes the user's name.
func (s *PlatformUserService) UpdateName(ctx context.Context, id uuid.UUID, first, last string) (*domain.PlatformUser, error) {
	first, last = strings.TrimSpace(first), strings.TrimSpace(last)
	if first == "" {
		return nil, fmt.Errorf("%w: first name is required", domain.ErrInvalidInput)
	}
	if err := s.users.UpdateName(ctx, id, first, last); err != nil {
		return nil, err
	}
	return s.users.Get(ctx, id)
}

// Suspend blocks the account and ends its sessions.
func (s *PlatformUserService) Suspend(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	return s.restrict(ctx, id, "suspended", func(ctx context.Context) error {
		return s.users.SetStatus(ctx, id, domain.UserDisabled)
	})
}

// Reactivate lets a suspended user sign in again.
func (s *PlatformUserService) Reactivate(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	u, err := s.live(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Status != domain.UserDisabled {
		return nil, domain.Rule("This user is not suspended.")
	}
	if err := s.users.SetStatus(ctx, id, returningStatus(u)); err != nil {
		return nil, err
	}
	return s.users.Get(ctx, id)
}

// Lock blocks sign-in for a while and ends the user's sessions.
func (s *PlatformUserService) Lock(ctx context.Context, id uuid.UUID, d time.Duration) (*domain.PlatformUser, error) {
	if d < time.Minute || d > maxUserLock {
		return nil, fmt.Errorf("%w: lock for between 1 minute and 1 year", domain.ErrInvalidInput)
	}
	until := time.Now().UTC().Add(d)
	return s.restrict(ctx, id, "locked", func(ctx context.Context) error {
		return s.users.Lock(ctx, id, &until)
	})
}

// Unlock lifts both an admin's lock and a failed sign-in lock.
func (s *PlatformUserService) Unlock(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	if err := s.users.Lock(ctx, id, nil); err != nil {
		return nil, err
	}
	return s.users.Get(ctx, id)
}

// ForceLogout ends every session. Access tokens stop working on their next use,
// because each request checks that its session is still active.
func (s *PlatformUserService) ForceLogout(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	if _, err := s.users.Get(ctx, id); err != nil {
		return nil, err
	}
	if err := s.sessions.RevokeAllForUser(ctx, id); err != nil {
		return nil, err
	}
	return s.users.Get(ctx, id)
}

// RevokeSession ends one session of the user.
func (s *PlatformUserService) RevokeSession(ctx context.Context, id, sessionID uuid.UUID) error {
	sess, err := s.sessions.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess.UserID != id {
		return domain.ErrNotFound
	}
	return s.sessions.Revoke(ctx, sessionID)
}

// SendPasswordLink emails a link to set a password. No password is ever shown.
func (s *PlatformUserService) SendPasswordLink(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	u, err := s.live(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Status == domain.UserDisabled {
		return nil, domain.Rule("Reactivate this user before sending a link.")
	}
	account, err := s.accounts.GetByIDUnscoped(ctx, id)
	if err != nil {
		return nil, err
	}
	send := s.inviter.SendReset
	if u.MustChangePassword {
		send = s.inviter.SendSetup // never chose a password: the longer-lived invite
	}
	return u, send(ctx, account, u.VenueName)
}

// ResetMFA turns two-step sign-in off for someone who lost their device.
func (s *PlatformUserService) ResetMFA(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	u, err := s.live(ctx, id)
	if err != nil {
		return nil, err
	}
	if !u.MFAEnabled {
		return nil, domain.Rule("This user has not turned on two-step sign-in.")
	}
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.accounts.SetMFAEnabled(ctx, id, false); err != nil {
			return err
		}
		return s.recovery.DeleteForUser(ctx, id)
	})
	if err != nil {
		return nil, err
	}
	return s.users.Get(ctx, id)
}

// Delete soft-deletes the account and ends its sessions.
func (s *PlatformUserService) Delete(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	return s.restrict(ctx, id, "deleted", func(ctx context.Context) error {
		return s.users.Delete(ctx, id)
	})
}

// Restore brings a deleted account back.
func (s *PlatformUserService) Restore(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	u, err := s.users.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.DeletedAt == nil {
		return nil, domain.Rule("This user is not deleted.")
	}
	if u.VenueDeleted {
		return nil, domain.Rule("Restore the venue first.")
	}
	if err := s.users.Restore(ctx, id, returningStatus(u)); err != nil {
		return nil, err
	}
	return s.users.Get(ctx, id)
}

// restrict applies a change that takes access away. It refuses to leave a venue
// without an owner who can sign in, and ends the user's sessions.
func (s *PlatformUserService) restrict(ctx context.Context, id uuid.UUID, verb string, apply func(context.Context) error) (*domain.PlatformUser, error) {
	u, err := s.live(ctx, id)
	if err != nil {
		return nil, err
	}
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		owners, err := s.users.LockActiveOwners(ctx, u.VenueID)
		if err != nil {
			return err
		}
		if lastOne(owners, id) {
			return domain.Rule(fmt.Sprintf(
				"This is the last active owner of %s, so the account cannot be %s. Make somebody else an owner first.",
				u.VenueName, verb))
		}
		if err := apply(ctx); err != nil {
			return err
		}
		return s.sessions.RevokeAllForUser(ctx, id)
	})
	if err != nil {
		return nil, err
	}
	return s.users.Get(ctx, id)
}

// live returns a user that is not deleted.
func (s *PlatformUserService) live(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error) {
	u, err := s.users.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.DeletedAt != nil {
		return nil, domain.Rule("This user is deleted. Restore the account first.")
	}
	return u, nil
}

// lastOne reports whether id is the only member of a protected group.
func lastOne(ids []uuid.UUID, id uuid.UUID) bool {
	return len(ids) == 1 && ids[0] == id
}

// returningStatus is the status of an account that gets its access back: it is
// still "invited" if its owner never chose a password.
func returningStatus(u *domain.PlatformUser) domain.UserStatus {
	if u.MustChangePassword {
		return domain.UserInvited
	}
	return domain.UserActive
}
