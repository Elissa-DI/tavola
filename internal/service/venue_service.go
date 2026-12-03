package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
	"github.com/Elissa-DI/tavola/pkg/secret"
)

// VenueService onboards venues. Venue creation is a platform-admin action: it
// provisions the venue, its default roles, and the owner account with a
// temporary password that must be changed on first login.
type VenueService struct {
	venues  repository.VenueRepository
	users   repository.UserRepository
	roles   repository.RoleRepository
	tx      repository.Tx
	inviter *Inviter
}

// NewVenueService constructs a VenueService.
func NewVenueService(
	venues repository.VenueRepository,
	users repository.UserRepository,
	roles repository.RoleRepository,
	tx repository.Tx,
	inviter *Inviter,
) *VenueService {
	return &VenueService{venues: venues, users: users, roles: roles, tx: tx, inviter: inviter}
}

// CreateVenueInput describes a new venue and its owner.
type CreateVenueInput struct {
	VenueName  string
	VenueType  domain.VenueType
	OwnerEmail string
	FirstName  string
	LastName   string
}

// CreateVenueResult returns the created venue and its owner. No password is
// returned or emailed: the owner receives a "set your password" link and
// chooses their own credential.
type CreateVenueResult struct {
	Venue *domain.Venue `json:"venue"`
	Owner *domain.User  `json:"owner"`
}

// Create provisions a venue, its default roles and an owner atomically.
func (s *VenueService) Create(ctx context.Context, in CreateVenueInput) (*CreateVenueResult, error) {
	if strings.TrimSpace(in.VenueName) == "" {
		return nil, fmt.Errorf("%w: venue name is required", domain.ErrInvalidInput)
	}
	if in.VenueType == "" {
		in.VenueType = domain.VenueRestaurant
	}
	// Create the account with an unguessable random password the owner never
	// learns; they set their own via the emailed link. must_change stays true as
	// defence in depth.
	randomPw, err := secret.TempPassword()
	if err != nil {
		return nil, err
	}
	pwHash, err := hash.Password(randomPw)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	venue := &domain.Venue{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		Name:       in.VenueName,
		Type:       in.VenueType,
		Deployment: domain.DeploymentPooled,
		Status:     domain.VenueActive,
		Modules:    defaultModules(),
	}
	owner := &domain.User{
		BaseEntity:         domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:            venue.ID,
		Email:              strings.ToLower(strings.TrimSpace(in.OwnerEmail)),
		PasswordHash:       pwHash,
		FirstName:          in.FirstName,
		LastName:           in.LastName,
		Status:             domain.UserActive,
		MustChangePassword: true,
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		venue.Slug, err = s.uniqueSlug(ctx, in.VenueName)
		if err != nil {
			return err
		}
		if err := s.venues.Create(ctx, venue); err != nil {
			return err
		}
		if err := s.users.Create(ctx, owner); err != nil {
			return err
		}
		ownerRoleID, err := s.seedDefaultRoles(ctx, venue.ID)
		if err != nil {
			return err
		}
		return s.roles.AssignToUser(ctx, owner.ID, ownerRoleID)
	})
	if err != nil {
		return nil, err
	}
	// Email the owner a set-password link (best-effort; logged on failure).
	if s.inviter != nil {
		_ = s.inviter.SendSetup(ctx, owner, venue.Name)
	}
	return &CreateVenueResult{Venue: venue, Owner: owner}, nil
}

// List returns venues the platform oversees.
func (s *VenueService) List(ctx context.Context) ([]domain.Venue, error) {
	return s.venues.List(ctx)
}

// SetStatus activates or suspends a venue.
func (s *VenueService) SetStatus(ctx context.Context, venueID uuid.UUID, status domain.VenueStatus) error {
	v, err := s.venues.GetByID(ctx, venueID)
	if err != nil {
		return err
	}
	v.Status = status
	return s.venues.Update(ctx, v)
}

// seedDefaultRoles creates the default roles for a venue and returns the Owner
// role id.
func (s *VenueService) seedDefaultRoles(ctx context.Context, venueID uuid.UUID) (uuid.UUID, error) {
	var ownerID uuid.UUID
	now := time.Now().UTC()
	for _, def := range domain.DefaultRoles {
		role := &domain.Role{
			BaseEntity:  domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
			VenueID:     venueID,
			Name:        def.Name,
			Description: def.Description,
			IsSystem:    true,
		}
		if err := s.roles.Create(ctx, role); err != nil {
			return uuid.Nil, err
		}
		perms := def.Permissions
		if def.Name == "Owner" {
			perms = domain.AllPermissionCodes()
		}
		if err := s.roles.SetPermissions(ctx, role.ID, perms); err != nil {
			return uuid.Nil, err
		}
		if def.Name == "Owner" {
			ownerID = role.ID
		}
	}
	return ownerID, nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// uniqueSlug derives a URL slug from name and ensures it is unique.
func (s *VenueService) uniqueSlug(ctx context.Context, name string) (string, error) {
	base := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "venue"
	}
	slug := base
	for i := 2; ; i++ {
		_, err := s.venues.GetBySlug(ctx, slug)
		if errors.Is(err, domain.ErrNotFound) {
			return slug, nil
		}
		if err != nil {
			return "", err
		}
		slug = fmt.Sprintf("%s-%d", base, i)
		if i > 1000 {
			return fmt.Sprintf("%s-%s", base, uuid.NewString()[:8]), nil
		}
	}
}

func defaultModules() map[domain.Module]bool {
	m := map[domain.Module]bool{}
	for _, mod := range domain.ToggleableModules {
		m[mod] = false
	}
	m[domain.ModuleReviews] = true
	m[domain.ModuleStaff] = true
	return m
}
