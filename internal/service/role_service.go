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

// RoleService manages a venue's roles and their permissions.
type RoleService struct {
	roles repository.RoleRepository
}

// NewRoleService constructs a RoleService.
func NewRoleService(roles repository.RoleRepository) *RoleService {
	return &RoleService{roles: roles}
}

// List returns all roles for a venue.
func (s *RoleService) List(ctx context.Context, venueID uuid.UUID) ([]domain.Role, error) {
	return s.roles.ListByVenue(ctx, venueID)
}

// CreateInput is the data for a custom role.
type CreateRoleInput struct {
	Name        string
	Description string
	Permissions []string
}

// Create adds a custom (non-system) role after validating its permissions
// against the catalog.
func (s *RoleService) Create(ctx context.Context, venueID uuid.UUID, in CreateRoleInput) (*domain.Role, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: role name is required", domain.ErrInvalidInput)
	}
	for _, p := range in.Permissions {
		if _, ok := domain.PermissionCatalog[p]; !ok {
			return nil, fmt.Errorf("%w: unknown permission %q", domain.ErrInvalidInput, p)
		}
	}
	now := time.Now().UTC()
	role := &domain.Role{
		BaseEntity:  domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:     venueID,
		Name:        name,
		Description: in.Description,
		IsSystem:    false,
		Permissions: in.Permissions,
	}
	if err := s.roles.Create(ctx, role); err != nil {
		return nil, err
	}
	if err := s.roles.SetPermissions(ctx, role.ID, in.Permissions); err != nil {
		return nil, err
	}
	return role, nil
}
