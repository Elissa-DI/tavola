package repository

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// PlatformUserRepository reads and manages venue users across every venue. Only
// the platform plane uses it; venue code goes through UserRepository.
type PlatformUserRepository interface {
	List(ctx context.Context, f domain.PlatformUserFilter) ([]domain.PlatformUser, int, error)
	Stats(ctx context.Context) (domain.PlatformUserStats, error)
	Get(ctx context.Context, id uuid.UUID) (*domain.PlatformUser, error)
	RoleNames(ctx context.Context) ([]string, error)
	UpdateName(ctx context.Context, id uuid.UUID, first, last string) error
	SetStatus(ctx context.Context, id uuid.UUID, status domain.UserStatus) error
	// Lock blocks sign-in and existing sessions until the given time; nil lifts
	// it along with any failed-login lock.
	Lock(ctx context.Context, id uuid.UUID, until *time.Time) error
	Delete(ctx context.Context, id uuid.UUID) error
	Restore(ctx context.Context, id uuid.UUID, status domain.UserStatus) error
	// LockActiveOwners returns the venue's owners who can sign in, and makes every
	// other caller for that venue wait until the surrounding Tx ends. Whatever can
	// cost a venue an owner calls it first, then decides from the returned ids.
	LockActiveOwners(ctx context.Context, venueID uuid.UUID) ([]uuid.UUID, error)
}

// PlatformAdminManager extends PlatformAdminRepository with the operations of
// the admin management screens.
type PlatformAdminManager interface {
	PlatformAdminRepository
	List(ctx context.Context) ([]domain.PlatformAdminView, error)
	// GetAnyByEmail also finds deleted admins.
	GetAnyByEmail(ctx context.Context, email string) (*domain.PlatformAdmin, error)
	UpdateName(ctx context.Context, id uuid.UUID, name string) error
	SetStatus(ctx context.Context, id uuid.UUID, status domain.UserStatus) error
	SoftDelete(ctx context.Context, id uuid.UUID) error
	// Revive turns a deleted admin back into an invited one.
	Revive(ctx context.Context, id uuid.UUID, name, passwordHash string) error
	// LockActive row-locks and returns the admins who can sign in (inside a Tx).
	LockActive(ctx context.Context) ([]uuid.UUID, error)

	CreateToken(ctx context.Context, t *domain.PlatformAdminToken) error
	// ConsumeToken marks a live token used and returns its admin, or ErrNotFound.
	ConsumeToken(ctx context.Context, tokenHash string) (uuid.UUID, error)
	DeleteTokens(ctx context.Context, adminID uuid.UUID) error
}

// PlatformSessionManager extends PlatformSessionRepository for session screens.
type PlatformSessionManager interface {
	PlatformSessionRepository
	ListByAdmin(ctx context.Context, adminID uuid.UUID) ([]domain.PlatformSession, error)
	RevokeAllForAdminExcept(ctx context.Context, adminID, keepID uuid.UUID) error
}

// VenueManager extends VenueRepository with the platform's venue lifecycle.
type VenueManager interface {
	VenueRepository
	SetPayTiming(ctx context.Context, id uuid.UUID, t domain.PayTiming) error
	// SlugTaken also counts deleted venues, which still hold their slug.
	SlugTaken(ctx context.Context, slug string) (bool, error)
	ListDeleted(ctx context.Context) ([]domain.Venue, error)
	GetDeleted(ctx context.Context, id uuid.UUID) (*domain.Venue, error)
	SoftDelete(ctx context.Context, id uuid.UUID, purgeAfter time.Time) error
	Restore(ctx context.Context, id uuid.UUID) error
	RevokeSessions(ctx context.Context, venueID uuid.UUID) error
}

// VenueTypeRepository persists the admin-managed venue types.
type VenueTypeRepository interface {
	List(ctx context.Context) ([]domain.VenueTypeDef, error)
	Get(ctx context.Context, key domain.VenueType) (*domain.VenueTypeDef, error)
	Create(ctx context.Context, t *domain.VenueTypeDef) error
	Update(ctx context.Context, t *domain.VenueTypeDef) error
	// Delete returns ErrConflict while a venue uses the type.
	Delete(ctx context.Context, key domain.VenueType) error
}

// RoleTemplateRepository persists default roles and applies them to venues.
type RoleTemplateRepository interface {
	List(ctx context.Context) ([]domain.RoleTemplate, error)
	Get(ctx context.Context, id uuid.UUID) (*domain.RoleTemplate, error)
	Create(ctx context.Context, t *domain.RoleTemplate) error
	Update(ctx context.Context, t *domain.RoleTemplate) error
	// ApplyToVenues gives every venue's system role of this name exactly these
	// permissions, returning the roles whose permissions really changed.
	ApplyToVenues(ctx context.Context, name string, codes []string) ([]uuid.UUID, error)

	VenueRoles(ctx context.Context, venueID uuid.UUID) ([]domain.VenueRole, error)
	UpdateRoleDescription(ctx context.Context, venueID, roleID uuid.UUID, description string) error
	// ExpireTokens makes the members of these roles refresh before their next
	// request, so their access token carries the new permissions. It returns the
	// number of live sessions affected.
	ExpireTokens(ctx context.Context, roleIDs []uuid.UUID) (int, error)
}

// SettingsRepository persists platform setting overrides.
type SettingsRepository interface {
	All(ctx context.Context) (map[string]string, error)
	// Save stores the values and removes the keys mapped to nil.
	Save(ctx context.Context, values map[string]*string, by uuid.UUID) error
}

// AuditStore extends AuditRepository with reads.
type AuditStore interface {
	AuditRepository
	List(ctx context.Context, f domain.AuditFilter) ([]domain.AuditLog, int, error)
	Stats(ctx context.Context, f domain.AuditFilter) (domain.AuditStats, error)
	Actions(ctx context.Context, venueID *uuid.UUID) ([]string, error)
	// Each streams the matching entries in order, for exports.
	Each(ctx context.Context, f domain.AuditFilter, fn func(domain.AuditLog) error) error
	// FindUser and FindAdmin resolve a typed email to an account, or nil.
	FindUser(ctx context.Context, venueSlug, email string) (*uuid.UUID, error)
	FindAdmin(ctx context.Context, email string) (*uuid.UUID, error)
	// NameLegacy gives entries written before actions had names a readable one.
	NameLegacy(ctx context.Context, name func(method, route string) (action, target string)) error
}
