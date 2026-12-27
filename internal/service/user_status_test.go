package service

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// The fakes embed the interface: a call the test did not expect panics.
type fakeUsers struct {
	repository.UserRepository
	user domain.User
}

func (f *fakeUsers) GetByID(context.Context, uuid.UUID, uuid.UUID) (*domain.User, error) {
	u := f.user
	return &u, nil
}
func (f *fakeUsers) Update(_ context.Context, u *domain.User) error { f.user = *u; return nil }
func (f *fakeUsers) SoftDelete(context.Context, uuid.UUID, uuid.UUID) error {
	f.user.Status = domain.UserDisabled
	return nil
}

type fakeSessions struct {
	repository.SessionRepository
	revoked []uuid.UUID
}

func (f *fakeSessions) RevokeAllForUser(_ context.Context, id uuid.UUID) error {
	f.revoked = append(f.revoked, id)
	return nil
}

func TestEndingStaffAccessRevokesSessions(t *testing.T) {
	venue, staff := uuid.New(), uuid.New()
	cases := map[string]struct {
		act  func(*UserService) error
		want int
	}{
		"suspend": {func(s *UserService) error {
			return s.SetStatus(context.Background(), venue, staff, domain.UserDisabled)
		}, 1},
		"remove": {func(s *UserService) error {
			return s.Remove(context.Background(), venue, staff)
		}, 1},
		"activate keeps sessions": {func(s *UserService) error {
			return s.SetStatus(context.Background(), venue, staff, domain.UserActive)
		}, 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			sessions := &fakeSessions{}
			svc := &UserService{users: &fakeUsers{}, sessions: sessions}
			if err := tc.act(svc); err != nil {
				t.Fatal(err)
			}
			if len(sessions.revoked) != tc.want {
				t.Fatalf("revoked %d times, want %d", len(sessions.revoked), tc.want)
			}
			if tc.want == 1 && sessions.revoked[0] != staff {
				t.Fatal("revoked somebody else's sessions")
			}
		})
	}
}
