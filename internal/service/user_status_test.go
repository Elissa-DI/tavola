package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// staffWorld is a venue held in memory. The embedded interfaces make any call a
// test did not expect panic.
type staffWorld struct {
	repository.UserRepository
	people  map[uuid.UUID]*domain.StaffProfile
	roles   map[uuid.UUID]domain.Role
	revoked []uuid.UUID
	expired []uuid.UUID
	offline []uuid.UUID
	ended   int
}

func (w *staffWorld) GetStaff(_ context.Context, _, id uuid.UUID) (*domain.StaffProfile, error) {
	p, ok := w.people[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	c := *p
	return &c, nil
}
func (w *staffWorld) Update(_ context.Context, u *domain.User) error {
	w.people[u.ID].User = *u
	return nil
}
func (w *staffWorld) SoftDelete(_ context.Context, _, id uuid.UUID) error {
	now := time.Now()
	w.people[id].DeletedAt = &now
	return nil
}
func (w *staffWorld) Restore(_ context.Context, _, id uuid.UUID, st domain.UserStatus) error {
	w.people[id].DeletedAt, w.people[id].Status = nil, st
	return nil
}
func (w *staffWorld) ReplaceRoles(_ context.Context, id uuid.UUID, ids []uuid.UUID) error {
	w.people[id].Roles = nil
	for _, r := range ids {
		role := w.roles[r]
		w.people[id].Roles = append(w.people[id].Roles, domain.StaffRole{ID: r, Name: role.Name, IsSystem: role.IsSystem})
	}
	return nil
}
func (w *staffWorld) ExpireTokens(_ context.Context, id uuid.UUID) error {
	w.expired = append(w.expired, id)
	return nil
}

type fakeRoles struct {
	repository.RoleRepository
	*staffWorld
}

func (f fakeRoles) GetByID(_ context.Context, _, id uuid.UUID) (*domain.Role, error) {
	r, ok := f.roles[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &r, nil
}
func (f fakeRoles) RolesForUser(_ context.Context, id uuid.UUID) ([]domain.Role, error) {
	var out []domain.Role
	for _, r := range f.people[id].Roles {
		out = append(out, f.roles[r.ID])
	}
	return out, nil
}

type fakeStaffSessions struct {
	repository.SessionRepository
	*staffWorld
}

func (f fakeStaffSessions) RevokeAllForUser(_ context.Context, id uuid.UUID) error {
	f.revoked = append(f.revoked, id)
	return nil
}

type fakeStaffWaiters struct {
	repository.WaiterRepository
	*staffWorld
}

func (f fakeStaffWaiters) SetAvailability(_ context.Context, _, id uuid.UUID, on bool) error {
	if !on {
		f.offline = append(f.offline, id)
	}
	return nil
}

type fakeOwners struct{ *staffWorld }

func (f fakeOwners) LockActiveOwners(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	for id, p := range f.people {
		if p.IsOwner() && p.Status == domain.UserActive && !p.IsDeleted() {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

type staffTx struct{}

func (staffTx) WithTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type staffFixture struct {
	*staffWorld
	svc                                *UserService
	owner, manager, waiter             uuid.UUID
	ownerRole, managerRole, waiterRole uuid.UUID
}

func newStaffFixture() staffFixture {
	w := &staffWorld{people: map[uuid.UUID]*domain.StaffProfile{}, roles: map[uuid.UUID]domain.Role{}}
	role := func(name string, perms ...string) uuid.UUID {
		id := uuid.New()
		w.roles[id] = domain.Role{BaseEntity: domain.BaseEntity{ID: id}, Name: name, IsSystem: true, Permissions: perms}
		return id
	}
	person := func(r uuid.UUID) uuid.UUID {
		id := uuid.New()
		w.people[id] = &domain.StaffProfile{User: domain.User{BaseEntity: domain.BaseEntity{ID: id}, Status: domain.UserActive}}
		_ = w.ReplaceRoles(context.Background(), id, []uuid.UUID{r})
		return id
	}
	f := staffFixture{staffWorld: w}
	f.ownerRole = role("Owner", domain.PermUsersManage, domain.PermOrdersCreate, domain.PermSubscriptionManage)
	f.managerRole = role("Manager", domain.PermUsersManage, domain.PermOrdersCreate)
	f.waiterRole = role("Waiter", domain.PermOrdersCreate)
	f.owner, f.manager, f.waiter = person(f.ownerRole), person(f.managerRole), person(f.waiterRole)
	f.svc = NewUserService(UserServiceDeps{
		Users: w, Roles: fakeRoles{staffWorld: w}, Sessions: fakeStaffSessions{staffWorld: w},
		Waiters: fakeStaffWaiters{staffWorld: w}, Owners: fakeOwners{w}, Tx: staffTx{},
		OnAccessChanged: func(context.Context, uuid.UUID) error { w.ended++; return nil },
	})
	return f
}

func TestEndingStaffAccess(t *testing.T) {
	ctx, venue := context.Background(), uuid.New()
	cases := map[string]struct {
		act  func(staffFixture) error
		ends bool
	}{
		"suspend": {func(f staffFixture) error {
			return f.svc.SetStatus(ctx, venue, f.manager, f.waiter, domain.UserDisabled)
		}, true},
		"remove": {func(f staffFixture) error { return f.svc.Remove(ctx, venue, f.manager, f.waiter) }, true},
		"activate keeps sessions": {func(f staffFixture) error {
			return f.svc.SetStatus(ctx, venue, f.manager, f.waiter, domain.UserActive)
		}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newStaffFixture()
			f.people[f.waiter].OnShift = true
			if err := tc.act(f); err != nil {
				t.Fatal(err)
			}
			got := len(f.revoked) == 1 && f.revoked[0] == f.waiter && len(f.offline) == 1 && f.ended == 1
			if got != tc.ends || (!tc.ends && len(f.revoked) > 0) {
				t.Fatalf("revoked=%v offline=%v ended=%d, want ends=%v", f.revoked, f.offline, f.ended, tc.ends)
			}
		})
	}
}

func TestStaffRules(t *testing.T) {
	ctx, venue := context.Background(), uuid.New()
	roles := func(f staffFixture, actor, user uuid.UUID, ids ...uuid.UUID) error {
		_, err := f.svc.Update(ctx, UpdateStaffInput{VenueID: venue, ActorID: actor, UserID: user, RoleIDs: &ids})
		return err
	}
	cases := map[string]struct {
		act  func(staffFixture) error
		want error
	}{
		"manager makes a waiter a manager": {func(f staffFixture) error { return roles(f, f.manager, f.waiter, f.managerRole) }, nil},
		"manager makes an owner":           {func(f staffFixture) error { return roles(f, f.manager, f.waiter, f.ownerRole) }, domain.ErrForbidden},
		"manager gives more than they have": {func(f staffFixture) error {
			id := uuid.New()
			f.roles[id] = domain.Role{BaseEntity: domain.BaseEntity{ID: id}, Name: "Accountant", Permissions: []string{domain.PermSubscriptionManage}}
			return roles(f, f.manager, f.waiter, id)
		}, domain.ErrForbidden},
		"manager demotes an owner": {func(f staffFixture) error { return roles(f, f.manager, f.owner, f.waiterRole) }, domain.ErrForbidden},
		"manager disables an owner": {func(f staffFixture) error {
			return f.svc.SetStatus(ctx, venue, f.manager, f.owner, domain.UserDisabled)
		}, domain.ErrForbidden},
		"manager signs an owner out": {func(f staffFixture) error { return f.svc.ForceLogout(ctx, venue, f.manager, f.owner) }, domain.ErrForbidden},
		"own roles":                  {func(f staffFixture) error { return roles(f, f.owner, f.owner, f.managerRole) }, domain.ErrForbidden},
		"own status":                 {func(f staffFixture) error { return f.svc.SetStatus(ctx, venue, f.owner, f.owner, domain.UserDisabled) }, domain.ErrForbidden},
		"own account":                {func(f staffFixture) error { return f.svc.Remove(ctx, venue, f.owner, f.owner) }, domain.ErrForbidden},
		"unknown role":               {func(f staffFixture) error { return roles(f, f.owner, f.waiter, uuid.New()) }, domain.ErrInvalidInput},
		"unknown person":             {func(f staffFixture) error { return roles(f, f.owner, uuid.New(), f.waiterRole) }, domain.ErrNotFound},
		"last working owner": {func(f staffFixture) error {
			// The acting owner is suspended in the meantime, so only one is left.
			second := f.people[f.manager]
			second.Roles = []domain.StaffRole{{ID: f.ownerRole, Name: "Owner", IsSystem: true}}
			second.Status = domain.UserDisabled
			return f.svc.Remove(ctx, venue, f.manager, f.owner)
		}, domain.ErrConflict},
		"one of two owners": {func(f staffFixture) error {
			f.people[f.manager].Roles = []domain.StaffRole{{ID: f.ownerRole, Name: "Owner", IsSystem: true}}
			return roles(f, f.manager, f.owner, f.waiterRole)
		}, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newStaffFixture()
			if err := tc.act(f); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if tc.want == nil && len(f.expired) != 1 {
				t.Fatal("a role change must expire access tokens")
			}
			if tc.want != nil && len(f.expired)+len(f.revoked) != 0 {
				t.Fatal("a refused change must do nothing")
			}
		})
	}
}

func TestRestoreStaff(t *testing.T) {
	ctx, venue := context.Background(), uuid.New()
	f := newStaffFixture()
	f.people[f.waiter].MustChangePassword = true // never signed in
	if err := f.svc.Remove(ctx, venue, f.manager, f.waiter); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Remove(ctx, venue, f.manager, f.waiter); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a removed person must not be found, got %v", err)
	}
	p, err := f.svc.Restore(ctx, venue, f.manager, f.waiter)
	if err != nil || p.Status != domain.UserInvited || p.IsDeleted() {
		t.Fatalf("restore: %+v, %v", p, err)
	}
	f.people[f.owner].DeletedAt = &time.Time{}
	if _, err := f.svc.Restore(ctx, venue, f.manager, f.owner); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("a manager must not bring an owner back, got %v", err)
	}
}
