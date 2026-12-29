package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// oneRoleRepo gives every actor the same role and remembers what was created.
type oneRoleRepo struct {
	repository.RoleRepository
	held    domain.Role
	created int
}

func (r *oneRoleRepo) RolesForUser(context.Context, uuid.UUID) ([]domain.Role, error) {
	return []domain.Role{r.held}, nil
}
func (r *oneRoleRepo) Create(context.Context, *domain.Role) error { r.created++; return nil }
func (r *oneRoleRepo) SetPermissions(context.Context, uuid.UUID, []string) error {
	return nil
}

func TestCreateRoleOnlyWithHeldPermissions(t *testing.T) {
	for name, tc := range map[string]struct {
		perms []string
		want  error
	}{
		"held":            {[]string{domain.PermOrdersCreate}, nil},
		"none":            {nil, nil},
		"one not held":    {[]string{domain.PermOrdersCreate, domain.PermSubscriptionManage}, domain.ErrForbidden},
		"not a known one": {[]string{"nope"}, domain.ErrInvalidInput},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &oneRoleRepo{held: domain.Role{Name: "Manager", Permissions: []string{domain.PermOrdersCreate}}}
			_, err := NewRoleService(repo, staffTx{}).Create(context.Background(), uuid.New(), uuid.New(),
				CreateRoleInput{Name: "Extra", Permissions: tc.perms})
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if (repo.created == 1) != (tc.want == nil) {
				t.Fatalf("created %d roles", repo.created)
			}
		})
	}
}
