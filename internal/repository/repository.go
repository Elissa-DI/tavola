// Package repository declares the data-access ports (interfaces) the service
// layer depends on. Concrete implementations live in subpackages (postgres).
// Services must depend on these interfaces, never on an implementation.
package repository

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// Tx runs fn inside a database transaction, rolling back on error. It lets
// services compose multi-table mutations without importing the DB driver.
type Tx interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// VenueRepository persists venues.
type VenueRepository interface {
	Create(ctx context.Context, v *domain.Venue) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Venue, error)
	GetBySlug(ctx context.Context, slug string) (*domain.Venue, error)
	Update(ctx context.Context, v *domain.Venue) error
}

// UserRepository persists staff users. All reads are tenant-scoped by venue.
type UserRepository interface {
	Create(ctx context.Context, u *domain.User) error
	GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.User, error)
	GetByEmail(ctx context.Context, venueID uuid.UUID, email string) (*domain.User, error)
	ListByVenue(ctx context.Context, venueID uuid.UUID) ([]domain.User, error)
	Update(ctx context.Context, u *domain.User) error
}

// RoleRepository persists roles and their permission assignments.
type RoleRepository interface {
	Create(ctx context.Context, r *domain.Role) error
	GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.Role, error)
	ListByVenue(ctx context.Context, venueID uuid.UUID) ([]domain.Role, error)
	SetPermissions(ctx context.Context, roleID uuid.UUID, codes []string) error
	// AssignToUser links a role to a user.
	AssignToUser(ctx context.Context, userID, roleID uuid.UUID) error
	// RolesForUser returns the user's roles with permissions populated.
	RolesForUser(ctx context.Context, userID uuid.UUID) ([]domain.Role, error)
}

// PermissionRepository manages the global permission catalog.
type PermissionRepository interface {
	Upsert(ctx context.Context, p domain.Permission) error
	List(ctx context.Context) ([]domain.Permission, error)
}

// SessionRepository persists refresh sessions for revocation support.
type SessionRepository interface {
	Create(ctx context.Context, s *domain.Session) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Session, error)
	GetByRefreshHash(ctx context.Context, hash string) (*domain.Session, error)
	Rotate(ctx context.Context, id uuid.UUID, newHash string, expiresAt time.Time) error
	Revoke(ctx context.Context, id uuid.UUID) error
	RevokeAllForUser(ctx context.Context, userID uuid.UUID) error
	IsActive(ctx context.Context, id uuid.UUID) (bool, error)
}

// AuditRepository persists audit-trail entries.
type AuditRepository interface {
	Insert(ctx context.Context, a *domain.AuditLog) error
}

// NotificationRepository persists notification logs and in-app feed items.
type NotificationRepository interface {
	Insert(ctx context.Context, n *domain.Notification) error
	MarkSent(ctx context.Context, id uuid.UUID) error
	MarkFailed(ctx context.Context, id uuid.UUID, errMsg string) error
	InsertInApp(ctx context.Context, n *domain.InAppNotification) error
	ListInApp(ctx context.Context, venueID, userID uuid.UUID, limit int) ([]domain.InAppNotification, error)
	MarkInAppRead(ctx context.Context, venueID, userID, id uuid.UUID) error
}
