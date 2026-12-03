package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// AccountService provides a user's self-service account operations: viewing and
// revoking their own sessions, and deleting their account.
type AccountService struct {
	users    repository.UserRepository
	sessions repository.SessionRepository
}

// NewAccountService constructs an AccountService.
func NewAccountService(users repository.UserRepository, sessions repository.SessionRepository) *AccountService {
	return &AccountService{users: users, sessions: sessions}
}

// SessionView is a session annotated with whether it is the caller's current one.
type SessionView struct {
	domain.Session
	Current bool `json:"current"`
	Active  bool `json:"active"`
}

// ListSessions returns the user's sessions, marking the current one.
func (s *AccountService) ListSessions(ctx context.Context, userID, currentSession uuid.UUID) ([]SessionView, error) {
	sessions, err := s.sessions.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]SessionView, 0, len(sessions))
	for _, sess := range sessions {
		out = append(out, SessionView{
			Session: sess,
			Current: sess.ID == currentSession,
			Active:  sess.IsActive(),
		})
	}
	return out, nil
}

// RevokeSession revokes one of the user's own sessions. It verifies ownership so
// a user cannot revoke another user's session by guessing an id.
func (s *AccountService) RevokeSession(ctx context.Context, userID, sessionID uuid.UUID) error {
	sess, err := s.sessions.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess.UserID != userID {
		return domain.ErrNotFound
	}
	return s.sessions.Revoke(ctx, sessionID)
}

// RevokeOtherSessions revokes every session except the caller's current one
// ("log out everywhere else").
func (s *AccountService) RevokeOtherSessions(ctx context.Context, userID, currentSession uuid.UUID) error {
	return s.sessions.RevokeAllForUserExcept(ctx, userID, currentSession)
}

// DeleteAccount soft-deletes the account and revokes all sessions. This is the
// minimal, reversible step only.
//
// TODO(perfectionism-1): full right-to-erasure (anonymization across every table
// that stores this user's data) is specified in docs/PERFECTIONISM_LEVEL_1.md
// and is NOT implemented here. Do not represent this as erasure/GDPR-complete.
func (s *AccountService) DeleteAccount(ctx context.Context, venueID, userID uuid.UUID) error {
	if err := s.users.SoftDelete(ctx, venueID, userID); err != nil {
		return err
	}
	return s.sessions.RevokeAllForUser(ctx, userID)
}
