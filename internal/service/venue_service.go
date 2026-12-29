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

// VenueService onboards and manages venues. These are platform-admin actions:
// creating one provisions the venue, its default roles, and the owner account
// with a temporary password that must be changed on first login.
type VenueService struct {
	venues    repository.VenueManager
	users     repository.UserRepository
	roles     repository.RoleRepository
	types     repository.VenueTypeRepository
	templates repository.RoleTemplateRepository
	tx        repository.Tx
	inviter   *Inviter
	admins    *PlatformAdminService
}

// VenueDeps are the collaborators of VenueService.
type VenueDeps struct {
	Venues    repository.VenueManager
	Users     repository.UserRepository
	Roles     repository.RoleRepository
	Types     repository.VenueTypeRepository
	Templates repository.RoleTemplateRepository
	Tx        repository.Tx
	Inviter   *Inviter
	Admins    *PlatformAdminService
}

// NewVenueService constructs a VenueService.
func NewVenueService(d VenueDeps) *VenueService {
	return &VenueService{venues: d.Venues, users: d.Users, roles: d.Roles, types: d.Types,
		templates: d.Templates, tx: d.Tx, inviter: d.Inviter, admins: d.Admins}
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
	if err := s.checkType(ctx, in.VenueType, ""); err != nil {
		return nil, err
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
		Name:       strings.TrimSpace(in.VenueName),
		Type:       in.VenueType,
		Deployment: domain.DeploymentPooled,
		Status:     domain.VenueActive,
		Modules:    defaultModules(),
		PayTiming:  domain.PayFirst,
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

// Get returns one venue.
func (s *VenueService) Get(ctx context.Context, id uuid.UUID) (*domain.Venue, error) {
	return s.venues.GetByID(ctx, id)
}

// ListDeleted returns the soft-deleted venues with their purge dates.
func (s *VenueService) ListDeleted(ctx context.Context) ([]domain.Venue, error) {
	return s.venues.ListDeleted(ctx)
}

// Update changes a venue's name and type. The slug stays: printed QR codes and
// the staff's sign-in depend on it.
func (s *VenueService) Update(ctx context.Context, id uuid.UUID, name string, t domain.VenueType) (*domain.Venue, error) {
	v, err := s.venues.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if name = strings.TrimSpace(name); name == "" {
		return nil, fmt.Errorf("%w: venue name is required", domain.ErrInvalidInput)
	}
	if err := s.checkType(ctx, t, v.Type); err != nil {
		return nil, err
	}
	v.Name, v.Type = name, t
	if err := s.venues.Update(ctx, v); err != nil {
		return nil, err
	}
	return s.venues.GetByID(ctx, id)
}

// checkType accepts an active venue type, or the one the venue already has.
func (s *VenueService) checkType(ctx context.Context, t, current domain.VenueType) error {
	if t == "" {
		return fmt.Errorf("%w: choose a venue type", domain.ErrInvalidInput)
	}
	if t == current {
		return nil
	}
	def, err := s.types.Get(ctx, t)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && !def.Active) {
		return fmt.Errorf("%w: this venue type is not available", domain.ErrInvalidInput)
	}
	return err
}

// SetStatus activates, suspends or closes a venue. Anything but active signs
// everybody out; the session gate then refuses new sessions.
func (s *VenueService) SetStatus(ctx context.Context, venueID uuid.UUID, status domain.VenueStatus) error {
	v, err := s.venues.GetByID(ctx, venueID)
	if err != nil {
		return err
	}
	v.Status = status
	return s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.venues.Update(ctx, v); err != nil {
			return err
		}
		if status == domain.VenueActive {
			return nil
		}
		return s.venues.RevokeSessions(ctx, venueID)
	})
}

// Delete soft-deletes a venue after the admin typed its name and their own
// password. Only the date its data may be erased is recorded; nothing is erased.
func (s *VenueService) Delete(ctx context.Context, adminID, id uuid.UUID, confirmName, password string) (*domain.Venue, error) {
	v, err := s.venues.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(confirmName) != v.Name {
		return nil, fmt.Errorf("%w: type the venue's name exactly to confirm", domain.ErrInvalidInput)
	}
	if err := s.admins.Reauthenticate(ctx, adminID, password); err != nil {
		return nil, err
	}
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.venues.SoftDelete(ctx, id, time.Now().UTC().Add(domain.VenuePurgeWindow)); err != nil {
			return err
		}
		return s.venues.RevokeSessions(ctx, id)
	})
	if err != nil {
		return nil, err
	}
	return s.venues.GetDeleted(ctx, id)
}

// Restore brings a deleted venue back until its purge date.
func (s *VenueService) Restore(ctx context.Context, id uuid.UUID) (*domain.Venue, error) {
	v, err := s.venues.GetDeleted(ctx, id)
	if err != nil {
		return nil, err
	}
	if v.PurgeAfter == nil || !v.PurgeAfter.After(time.Now()) {
		return nil, domain.Rule("The 30 days to restore this venue are over.")
	}
	if err := s.venues.Restore(ctx, id); err != nil {
		return nil, err
	}
	return s.venues.GetByID(ctx, id)
}

// StatusBySlug returns the status of a live venue, or ErrNotFound.
func (s *VenueService) StatusBySlug(ctx context.Context, slug string) (domain.VenueStatus, error) {
	v, err := s.venues.GetBySlug(ctx, slug)
	if err != nil {
		return "", err
	}
	return v.Status, nil
}

// seedDefaultRoles copies the role templates into a venue and returns the Owner
// role id.
func (s *VenueService) seedDefaultRoles(ctx context.Context, venueID uuid.UUID) (uuid.UUID, error) {
	templates, err := s.templates.List(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	var ownerID uuid.UUID
	now := time.Now().UTC()
	for _, t := range templates {
		role := &domain.Role{
			BaseEntity:  domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
			VenueID:     venueID,
			Name:        t.Name,
			Description: t.Description,
			IsSystem:    true,
		}
		if err := s.roles.Create(ctx, role); err != nil {
			return uuid.Nil, err
		}
		perms := t.Permissions
		if t.Locked {
			perms, ownerID = domain.AllPermissionCodes(), role.ID
		}
		if err := s.roles.SetPermissions(ctx, role.ID, perms); err != nil {
			return uuid.Nil, err
		}
	}
	if ownerID == uuid.Nil {
		return uuid.Nil, errors.New("the Owner role template is missing")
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
		taken, err := s.venues.SlugTaken(ctx, slug)
		if err != nil {
			return "", err
		}
		if !taken {
			return slug, nil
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
