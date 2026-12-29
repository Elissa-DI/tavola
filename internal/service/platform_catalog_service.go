package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// --- Venue types ---

// VenueTypeService manages the kinds of venue Tavola supports.
type VenueTypeService struct {
	types repository.VenueTypeRepository
}

// NewVenueTypeService constructs a VenueTypeService.
func NewVenueTypeService(types repository.VenueTypeRepository) *VenueTypeService {
	return &VenueTypeService{types: types}
}

// VenueTypeInput is what an admin can set on a type. The key never changes.
type VenueTypeInput struct {
	Name      string
	Icon      string
	Active    bool
	SortOrder int
}

var iconRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (in *VenueTypeInput) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 2 {
		return fmt.Errorf("%w: name must have at least 2 characters", domain.ErrInvalidInput)
	}
	if !iconRe.MatchString(in.Icon) {
		return fmt.Errorf("%w: icon is not valid", domain.ErrInvalidInput)
	}
	return nil
}

// List returns every type in display order.
func (s *VenueTypeService) List(ctx context.Context) ([]domain.VenueTypeDef, error) {
	return s.types.List(ctx)
}

// Create adds a type; its key comes from the name.
func (s *VenueTypeService) Create(ctx context.Context, in VenueTypeInput) (*domain.VenueTypeDef, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	key := domain.VenueType(strings.Trim(slugRe.ReplaceAllString(strings.ToLower(in.Name), "_"), "_"))
	if key == "" {
		return nil, fmt.Errorf("%w: name needs at least one letter or number", domain.ErrInvalidInput)
	}
	t := &domain.VenueTypeDef{Key: key, Name: in.Name, Icon: in.Icon, Active: in.Active, SortOrder: in.SortOrder}
	if err := s.types.Create(ctx, t); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return nil, domain.Rule("A venue type with this name already exists.")
		}
		return nil, err
	}
	return s.types.Get(ctx, key)
}

// Update changes a type. At least one type stays active, or no venue could be
// created.
func (s *VenueTypeService) Update(ctx context.Context, key domain.VenueType, in VenueTypeInput) (*domain.VenueTypeDef, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	t, err := s.types.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if t.Active && !in.Active {
		if err := s.notLastActive(ctx, key); err != nil {
			return nil, err
		}
	}
	t.Name, t.Icon, t.Active, t.SortOrder = in.Name, in.Icon, in.Active, in.SortOrder
	if err := s.types.Update(ctx, t); err != nil {
		return nil, err
	}
	return s.types.Get(ctx, key)
}

// Delete removes a type no venue uses.
func (s *VenueTypeService) Delete(ctx context.Context, key domain.VenueType) error {
	t, err := s.types.Get(ctx, key)
	if err != nil {
		return err
	}
	const inUse = "Venues use this type, so it cannot be deleted. Deactivate it instead."
	if t.Venues > 0 {
		return domain.Rule(inUse)
	}
	if t.Active {
		if err := s.notLastActive(ctx, key); err != nil {
			return err
		}
	}
	if err := s.types.Delete(ctx, key); err != nil {
		if errors.Is(err, domain.ErrConflict) { // a venue took it meanwhile
			return domain.Rule(inUse)
		}
		return err
	}
	return nil
}

func (s *VenueTypeService) notLastActive(ctx context.Context, key domain.VenueType) error {
	types, err := s.types.List(ctx)
	if err != nil {
		return err
	}
	for _, t := range types {
		if t.Active && t.Key != key {
			return nil
		}
	}
	return domain.Rule("At least one venue type must stay active.")
}

// --- Permissions and role templates ---

// RoleTemplateService manages the default roles given to new venues and the
// roles of existing ones.
type RoleTemplateService struct {
	templates repository.RoleTemplateRepository
	roles     repository.RoleRepository
	venues    repository.VenueRepository
	tx        repository.Tx
}

// NewRoleTemplateService constructs a RoleTemplateService.
func NewRoleTemplateService(templates repository.RoleTemplateRepository, roles repository.RoleRepository, venues repository.VenueRepository, tx repository.Tx) *RoleTemplateService {
	return &RoleTemplateService{templates: templates, roles: roles, venues: venues, tx: tx}
}

// Sync creates missing templates from the code's defaults and hands permissions
// that are new to the catalog to the templates that should have them. Edits made
// by an admin stay. It runs at every start.
func (s *RoleTemplateService) Sync(ctx context.Context) error {
	stored, err := s.templates.List(ctx)
	if err != nil {
		return err
	}
	byName := make(map[string]*domain.RoleTemplate, len(stored))
	for i := range stored {
		byName[stored[i].Name] = &stored[i]
	}
	catalog := domain.AllPermissionCodes()
	sort.Strings(catalog)

	for i, def := range domain.DefaultRoles {
		defaults := def.Permissions
		if def.Name == domain.OwnerRole {
			defaults = catalog
		}
		t, ok := byName[def.Name]
		if !ok {
			if err := s.templates.Create(ctx, &domain.RoleTemplate{
				ID: uuid.New(), Name: def.Name, Description: def.Description,
				Permissions: defaults, KnownPermissions: catalog, SortOrder: (i + 1) * 10,
			}); err != nil {
				return err
			}
			continue
		}
		next, changed := domain.SyncPermissions(t.Permissions, defaults, t.KnownPermissions)
		if t.Locked {
			next, changed = catalog, !sameCodes(t.Permissions, catalog)
		}
		if changed || !sameCodes(t.KnownPermissions, catalog) {
			t.Permissions, t.KnownPermissions = next, catalog
			if err := s.templates.Update(ctx, t); err != nil {
				return err
			}
		}
	}
	return nil
}

// PermissionInfo is a catalog entry with the default roles that hold it.
type PermissionInfo struct {
	Code        string   `json:"code"`
	Description string   `json:"description"`
	Group       string   `json:"group"`
	Roles       []string `json:"roles"`
}

// Permissions returns the catalog, grouped by the part before the dot.
func (s *RoleTemplateService) Permissions(ctx context.Context) ([]PermissionInfo, error) {
	templates, err := s.templates.List(ctx)
	if err != nil {
		return nil, err
	}
	codes := domain.AllPermissionCodes()
	sort.Strings(codes)
	out := make([]PermissionInfo, 0, len(codes))
	for _, code := range codes {
		group, _, _ := strings.Cut(code, ".")
		info := PermissionInfo{Code: code, Description: domain.PermissionCatalog[code], Group: group, Roles: []string{}}
		for _, t := range templates {
			if t.Locked || contains(t.Permissions, code) {
				info.Roles = append(info.Roles, t.Name)
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// List returns the templates.
func (s *RoleTemplateService) List(ctx context.Context) ([]domain.RoleTemplate, error) {
	return s.templates.List(ctx)
}

// Update edits a template. Only venues created afterwards get the change; Apply
// brings it to the existing ones.
func (s *RoleTemplateService) Update(ctx context.Context, id uuid.UUID, description string, perms []string) (*domain.RoleTemplate, error) {
	t, err := s.templates.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if t.Locked {
		return nil, domain.Rule("The Owner role always has every permission.")
	}
	if perms, err = validCodes(perms); err != nil {
		return nil, err
	}
	t.Description, t.Permissions = strings.TrimSpace(description), perms
	if err := s.templates.Update(ctx, t); err != nil {
		return nil, err
	}
	return s.templates.Get(ctx, id)
}

// TemplateApplied says what a template change reached.
type TemplateApplied struct {
	RolesChanged int `json:"roles_changed"`
	Sessions     int `json:"sessions"` // signed-in sessions that refresh now
}

// Apply gives the matching system role of every existing venue the template's
// permissions, and makes the people holding it refresh their access.
func (s *RoleTemplateService) Apply(ctx context.Context, id uuid.UUID) (*TemplateApplied, error) {
	t, err := s.templates.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	res := &TemplateApplied{}
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		changed, err := s.templates.ApplyToVenues(ctx, t.Name, t.Permissions)
		if err != nil {
			return err
		}
		res.RolesChanged = len(changed)
		res.Sessions, err = s.templates.ExpireTokens(ctx, changed)
		return err
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// VenueRoles returns a venue's roles with their member counts.
func (s *RoleTemplateService) VenueRoles(ctx context.Context, venueID uuid.UUID) ([]domain.VenueRole, error) {
	if _, err := s.venues.GetByID(ctx, venueID); err != nil {
		return nil, err
	}
	return s.templates.VenueRoles(ctx, venueID)
}

// UpdateVenueRole edits one role of one venue. Its members' access tokens are
// refused until they refresh, which the web app does by itself.
func (s *RoleTemplateService) UpdateVenueRole(ctx context.Context, venueID, roleID uuid.UUID, description string, perms []string) error {
	role, err := s.roles.GetByID(ctx, venueID, roleID)
	if err != nil {
		return err
	}
	if role.IsSystem && role.Name == domain.OwnerRole {
		return domain.Rule("The Owner role always has every permission.")
	}
	if perms, err = validCodes(perms); err != nil {
		return err
	}
	return s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.templates.UpdateRoleDescription(ctx, venueID, roleID, strings.TrimSpace(description)); err != nil {
			return err
		}
		if sameCodes(role.Permissions, perms) {
			return nil
		}
		if err := s.roles.SetPermissions(ctx, roleID, perms); err != nil {
			return err
		}
		_, err := s.templates.ExpireTokens(ctx, []uuid.UUID{roleID})
		return err
	})
}

// validCodes checks codes against the catalog and returns them sorted and unique.
func validCodes(codes []string) ([]string, error) {
	seen := make(map[string]bool, len(codes))
	out := make([]string, 0, len(codes))
	for _, c := range codes {
		if _, ok := domain.PermissionCatalog[c]; !ok {
			return nil, fmt.Errorf("%w: unknown permission %q", domain.ErrInvalidInput, c)
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// sameCodes compares two permission sets, ignoring order.
func sameCodes(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]bool, len(a))
	for _, x := range a {
		set[x] = true
	}
	for _, x := range b {
		if !set[x] {
			return false
		}
	}
	return true
}

// --- Feature usage ---

// FeatureUsageService counts how far each feature reaches.
type FeatureUsageService struct {
	venues   repository.VenueRepository
	packages repository.PackageRepository
	subs     repository.SubscriptionRepository
}

// NewFeatureUsageService constructs a FeatureUsageService.
func NewFeatureUsageService(venues repository.VenueRepository, packages repository.PackageRepository, subs repository.SubscriptionRepository) *FeatureUsageService {
	return &FeatureUsageService{venues: venues, packages: packages, subs: subs}
}

// Usage counts, per catalog feature, the venues entitled to it and those that
// also have it switched on.
func (s *FeatureUsageService) Usage(ctx context.Context) ([]domain.FeatureUsage, error) {
	venues, err := s.venues.List(ctx)
	if err != nil {
		return nil, err
	}
	pkgs, err := s.packages.List(ctx)
	if err != nil {
		return nil, err
	}
	subs, err := s.subs.List(ctx)
	if err != nil {
		return nil, err
	}
	return countFeatureUsage(venues, pkgs, subs, time.Now()), nil
}

func countFeatureUsage(venues []domain.Venue, pkgs []domain.Package, subs []domain.Subscription, now time.Time) []domain.FeatureUsage {
	pkgByID := make(map[uuid.UUID]*domain.Package, len(pkgs))
	for i := range pkgs {
		pkgByID[pkgs[i].ID] = &pkgs[i]
	}
	subByVenue := make(map[uuid.UUID]*domain.Subscription, len(subs))
	for i := range subs {
		subByVenue[subs[i].VenueID] = &subs[i]
	}
	out := make([]domain.FeatureUsage, len(domain.FeatureCatalog))
	for i, def := range domain.FeatureCatalog {
		out[i].Feature = def.Key
	}
	for _, v := range venues {
		var pkg *domain.Package
		sub := subByVenue[v.ID]
		if sub != nil {
			pkg = pkgByID[sub.PackageID]
		}
		ent := domain.ResolveEntitlements(v.ID, pkg, sub, now)
		for i, def := range domain.FeatureCatalog {
			if !ent.Allows(def.Key) {
				continue
			}
			out[i].Entitled++
			// A feature the owner cannot switch is on for everybody entitled.
			if _, switchable := def.Key.Module(); !switchable || domain.FeatureOn(ent, v, def.Key) {
				out[i].Enabled++
			}
		}
	}
	return out
}
