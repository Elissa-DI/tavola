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
	List(ctx context.Context) ([]domain.Venue, error)
	Update(ctx context.Context, v *domain.Venue) error
}

// UserRepository persists staff users. All reads are tenant-scoped by venue,
// except GetByIDUnscoped which is used by flows that only hold a user id (e.g.
// password reset) and must still verify the venue afterwards.
type UserRepository interface {
	Create(ctx context.Context, u *domain.User) error
	GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.User, error)
	GetByIDUnscoped(ctx context.Context, id uuid.UUID) (*domain.User, error)
	GetByEmail(ctx context.Context, venueID uuid.UUID, email string) (*domain.User, error)
	ListByVenue(ctx context.Context, venueID uuid.UUID) ([]domain.User, error)
	Update(ctx context.Context, u *domain.User) error

	// SetPassword updates the hash, clears must_change_password, stamps
	// password_changed_at, and resets the failed-login state in one statement.
	SetPassword(ctx context.Context, id uuid.UUID, hash string, mustChange bool) error
	// RecordLoginFailure increments the failed-login counter and returns the new value.
	RecordLoginFailure(ctx context.Context, id uuid.UUID) (int, error)
	// ResetLoginState zeroes the failed-login counter and clears any lock.
	ResetLoginState(ctx context.Context, id uuid.UUID) error
	// Lock sets locked_until for an account.
	Lock(ctx context.Context, id uuid.UUID, until time.Time) error
	// SoftDelete marks the account deleted and disabled (reversible step).
	SoftDelete(ctx context.Context, venueID, id uuid.UUID) error
	// StaleTempPasswords returns active users whose temporary password is still
	// unchanged, whose account predates createdBefore, that are under maxReminders
	// nudges, and that were last reminded before remindedBefore (reminder job).
	StaleTempPasswords(ctx context.Context, createdBefore, remindedBefore time.Time, maxReminders int) ([]domain.User, error)
	// RecordTempPasswordReminder bumps the reminder counter and send timestamp.
	RecordTempPasswordReminder(ctx context.Context, id uuid.UUID) error

	// SetMFASecret stores the encrypted TOTP seed (enrollment, pre-confirm).
	SetMFASecret(ctx context.Context, id uuid.UUID, secretEnc string) error
	// SetMFAEnabled activates or deactivates MFA (deactivation clears the seed).
	SetMFAEnabled(ctx context.Context, id uuid.UUID, enabled bool) error
	// SetEmailVerified marks the account's email as verified.
	SetEmailVerified(ctx context.Context, id uuid.UUID) error
	// ActivateInvited turns an invited account active. Any other status is left
	// alone, so it can never undo a suspension.
	ActivateInvited(ctx context.Context, id uuid.UUID) error
}

// MFARecoveryRepository persists one-time MFA recovery codes (hashed).
type MFARecoveryRepository interface {
	ReplaceForUser(ctx context.Context, userID uuid.UUID, codeHashes []string) error
	ConsumeByHash(ctx context.Context, userID uuid.UUID, codeHash string) (bool, error)
	CountActive(ctx context.Context, userID uuid.UUID) (int, error)
	DeleteForUser(ctx context.Context, userID uuid.UUID) error
}

// UserIdentityRepository persists third-party sign-in links.
type UserIdentityRepository interface {
	Create(ctx context.Context, i *domain.UserIdentity) error
	GetByProviderSubject(ctx context.Context, provider, subject string) (*domain.UserIdentity, error)
	ListByUser(ctx context.Context, userID uuid.UUID) ([]domain.UserIdentity, error)
	DeleteByProviderForUser(ctx context.Context, userID uuid.UUID, provider string) error
}

// EmailVerificationRepository persists single-use email verification tokens.
type EmailVerificationRepository interface {
	Create(ctx context.Context, t *domain.EmailVerificationToken) error
	GetByHash(ctx context.Context, tokenHash string) (*domain.EmailVerificationToken, error)
	MarkUsed(ctx context.Context, id uuid.UUID) error
	DeleteForUser(ctx context.Context, userID uuid.UUID) error
}

// PasswordResetRepository persists single-use password reset tokens (hashed).
type PasswordResetRepository interface {
	Create(ctx context.Context, t *domain.PasswordResetToken) error
	GetByHash(ctx context.Context, tokenHash string) (*domain.PasswordResetToken, error)
	MarkUsed(ctx context.Context, id uuid.UUID) error
	DeleteForUser(ctx context.Context, userID uuid.UUID) error
}

// PlatformAdminRepository persists Tavola platform super-admins.
type PlatformAdminRepository interface {
	Create(ctx context.Context, a *domain.PlatformAdmin) error
	GetByEmail(ctx context.Context, email string) (*domain.PlatformAdmin, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.PlatformAdmin, error)
	CountActive(ctx context.Context) (int, error)
	SetPassword(ctx context.Context, id uuid.UUID, hash string, mustChange bool) error
	RecordLoginFailure(ctx context.Context, id uuid.UUID) (int, error)
	ResetLoginState(ctx context.Context, id uuid.UUID) error
	Lock(ctx context.Context, id uuid.UUID, until time.Time) error
}

// PlatformSessionRepository persists platform-admin refresh sessions.
type PlatformSessionRepository interface {
	Create(ctx context.Context, s *domain.PlatformSession) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.PlatformSession, error)
	Rotate(ctx context.Context, id uuid.UUID, newHash string, expiresAt time.Time) error
	Revoke(ctx context.Context, id uuid.UUID) error
	RevokeAllForAdmin(ctx context.Context, adminID uuid.UUID) error
	IsActive(ctx context.Context, id uuid.UUID) (bool, error)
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
	RevokeAllForUserExcept(ctx context.Context, userID, keepID uuid.UUID) error
	ListByUser(ctx context.Context, userID uuid.UUID) ([]domain.Session, error)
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

// StationRepository persists service stations (tenant-scoped).
type StationRepository interface {
	Create(ctx context.Context, s *domain.Station) error
	GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.Station, error)
	ListByVenue(ctx context.Context, venueID uuid.UUID) ([]domain.Station, error)
	Update(ctx context.Context, s *domain.Station) error
	SoftDelete(ctx context.Context, venueID, id uuid.UUID) error
}

// MenuRepository persists the menu aggregate: categories, items, and an item's
// variants and modifier groups/modifiers. All reads are tenant-scoped.
type MenuRepository interface {
	// Categories.
	CreateCategory(ctx context.Context, c *domain.MenuCategory) error
	GetCategory(ctx context.Context, venueID, id uuid.UUID) (*domain.MenuCategory, error)
	ListCategories(ctx context.Context, venueID uuid.UUID) ([]domain.MenuCategory, error)
	UpdateCategory(ctx context.Context, c *domain.MenuCategory) error
	SoftDeleteCategory(ctx context.Context, venueID, id uuid.UUID) error

	// Items.
	CreateItem(ctx context.Context, i *domain.MenuItem) error
	GetItem(ctx context.Context, venueID, id uuid.UUID) (*domain.MenuItem, error)
	ListItems(ctx context.Context, venueID uuid.UUID) ([]domain.MenuItem, error)
	UpdateItem(ctx context.Context, i *domain.MenuItem) error
	SoftDeleteItem(ctx context.Context, venueID, id uuid.UUID) error

	// Variants (replace-all for an item).
	ReplaceVariants(ctx context.Context, itemID uuid.UUID, vs []domain.MenuVariant) error
	ListVariants(ctx context.Context, itemID uuid.UUID) ([]domain.MenuVariant, error)

	// Modifier groups + modifiers (replace-all for an item).
	ReplaceModifierGroups(ctx context.Context, itemID uuid.UUID, gs []domain.MenuModifierGroup) error
	ListModifierGroups(ctx context.Context, itemID uuid.UUID) ([]domain.MenuModifierGroup, error)

	// LiveMenu assembles the public, read-only menu: active categories with their
	// available items (and nested variants/modifiers), ordered for display.
	LiveMenu(ctx context.Context, venueID uuid.UUID) ([]domain.MenuCategoryView, error)
}

// TableRepository persists bookable spaces (tables/rooms), tenant-scoped.
type TableRepository interface {
	Create(ctx context.Context, t *domain.Table) error
	GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.Table, error)
	GetByPublicCode(ctx context.Context, venueID uuid.UUID, code string) (*domain.Table, error)
	ListByVenue(ctx context.Context, venueID uuid.UUID) ([]domain.Table, error)
	Update(ctx context.Context, t *domain.Table) error
	SetState(ctx context.Context, venueID, id uuid.UUID, state domain.TableState, heldUntil *time.Time) error
	SoftDelete(ctx context.Context, venueID, id uuid.UUID) error
	// ReleaseExpiredHolds reverts booked spaces whose hold has lapsed back to
	// available. Returns the number released. Drives the auto-release job.
	ReleaseExpiredHolds(ctx context.Context, now time.Time) (int, error)
}

// OrderFilter narrows an order listing. Zero values mean "no filter".
type OrderFilter struct {
	Status domain.OrderStatus
	Type   domain.OrderType
}

// TicketFilter narrows a ticket listing (station board / dispatch views).
type TicketFilter struct {
	Status    domain.TicketStatus
	StationID *uuid.UUID
	WaiterID  *uuid.UUID
}

// OrderRepository persists orders, their snapshotted line items, and the station
// tickets an order fans out into. Multi-table writes are composed by the service
// inside a Tx. All reads are tenant-scoped.
type OrderRepository interface {
	CreateOrder(ctx context.Context, o *domain.Order) error
	GetOrder(ctx context.Context, venueID, id uuid.UUID) (*domain.Order, error)
	ListOrders(ctx context.Context, venueID uuid.UUID, f OrderFilter) ([]domain.Order, error)
	UpdateOrder(ctx context.Context, o *domain.Order) error

	CreateTicket(ctx context.Context, t *domain.Ticket) error
	GetTicket(ctx context.Context, venueID, id uuid.UUID) (*domain.Ticket, error)
	ListTickets(ctx context.Context, venueID uuid.UUID, f TicketFilter) ([]domain.Ticket, error)
	ListTicketsByOrder(ctx context.Context, orderID uuid.UUID) ([]domain.Ticket, error)
	UpdateTicket(ctx context.Context, t *domain.Ticket) error

	CreateOrderItem(ctx context.Context, i *domain.OrderItem) error
	ListItemsByOrder(ctx context.Context, orderID uuid.UUID) ([]domain.OrderItem, error)
	ListItemsByTicket(ctx context.Context, ticketID uuid.UUID) ([]domain.OrderItem, error)
}

// WaiterRepository tracks per-venue waiter availability and supports fair
// dispatch (assigning a ready ticket to the lightest-loaded available waiter).
type WaiterRepository interface {
	SetAvailability(ctx context.Context, venueID, userID uuid.UUID, available bool) error
	GetAvailability(ctx context.Context, venueID, userID uuid.UUID) (bool, error)
	// LeastLoadedAvailable returns the available waiter in the venue with the
	// fewest active (assigned, not yet served/cancelled) tickets, or nil if none
	// are available. active-ticket counts are computed from the tickets table.
	LeastLoadedAvailable(ctx context.Context, venueID uuid.UUID) (*uuid.UUID, error)
}

// InvoiceFilter narrows an invoice listing. Zero values mean "no filter".
type InvoiceFilter struct {
	Status domain.InvoiceStatus
}

// InvoiceRepository persists invoices, their snapshotted line items, and the
// payments taken against them. Multi-table writes are composed by the service
// inside a Tx. All reads are tenant-scoped.
type InvoiceRepository interface {
	// NextNumber atomically allocates the venue's next invoice sequence value.
	// Must be called inside the same Tx that inserts the invoice.
	NextNumber(ctx context.Context, venueID uuid.UUID) (int64, error)

	CreateInvoice(ctx context.Context, inv *domain.Invoice) error
	GetInvoice(ctx context.Context, venueID, id uuid.UUID) (*domain.Invoice, error)
	// GetActiveByOrder returns the order's non-void invoice, or ErrNotFound.
	GetActiveByOrder(ctx context.Context, venueID, orderID uuid.UUID) (*domain.Invoice, error)
	ListInvoices(ctx context.Context, venueID uuid.UUID, f InvoiceFilter) ([]domain.Invoice, error)
	UpdateInvoice(ctx context.Context, inv *domain.Invoice) error

	CreateInvoiceItem(ctx context.Context, it *domain.InvoiceItem) error
	ListItemsByInvoice(ctx context.Context, invoiceID uuid.UUID) ([]domain.InvoiceItem, error)

	CreatePayment(ctx context.Context, p *domain.Payment) error
	GetPaymentByIdempotencyKey(ctx context.Context, venueID uuid.UUID, key string) (*domain.Payment, error)
	ListPaymentsByInvoice(ctx context.Context, invoiceID uuid.UUID) ([]domain.Payment, error)
}

// GuestFilter narrows a guest listing. Zero values mean "no filter".
type GuestFilter struct {
	Stage domain.GuestStage
}

// GuestRepository persists per-venue guest profiles and their aggregate stats.
type GuestRepository interface {
	Create(ctx context.Context, g *domain.Guest) error
	GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.Guest, error)
	GetByEmail(ctx context.Context, venueID uuid.UUID, email string) (*domain.Guest, error)
	GetByPhone(ctx context.Context, venueID uuid.UUID, phone string) (*domain.Guest, error)
	List(ctx context.Context, venueID uuid.UUID, f GuestFilter) ([]domain.Guest, error)
	Update(ctx context.Context, g *domain.Guest) error
	SoftDelete(ctx context.Context, venueID, id uuid.UUID) error

	// ListInactive returns opted-in guests whose last visit is older than before
	// and who have at least one visit, for win-back journeys.
	ListInactive(ctx context.Context, venueID uuid.UUID, before time.Time) ([]domain.Guest, error)
	// ListWithBirthday returns opted-in guests whose birthday falls on month/day,
	// across all venues, for the birthday job.
	ListWithBirthday(ctx context.Context, month, day int) ([]domain.Guest, error)
	// ListAllActive returns non-deleted guests with at least one visit, for the
	// nightly stage refresh (across all venues).
	ListForStageRefresh(ctx context.Context) ([]domain.Guest, error)
}

// LoyaltyRepository persists loyalty programs, promotions and their usage, the
// rewards ledger, per-guest program progress, and per-venue lifecycle settings.
type LoyaltyRepository interface {
	// Programs.
	CreateProgram(ctx context.Context, p *domain.LoyaltyProgram) error
	GetProgram(ctx context.Context, venueID, id uuid.UUID) (*domain.LoyaltyProgram, error)
	ListPrograms(ctx context.Context, venueID uuid.UUID) ([]domain.LoyaltyProgram, error)
	ListActiveProgramsByType(ctx context.Context, venueID uuid.UUID, t domain.ProgramType) ([]domain.LoyaltyProgram, error)
	UpdateProgram(ctx context.Context, p *domain.LoyaltyProgram) error
	SoftDeleteProgram(ctx context.Context, venueID, id uuid.UUID) error

	// Promotions.
	CreatePromotion(ctx context.Context, p *domain.Promotion) error
	GetPromotion(ctx context.Context, venueID, id uuid.UUID) (*domain.Promotion, error)
	GetPromotionByCode(ctx context.Context, venueID uuid.UUID, code string) (*domain.Promotion, error)
	ListPromotions(ctx context.Context, venueID uuid.UUID) ([]domain.Promotion, error)
	ListAutoPromotions(ctx context.Context, venueID uuid.UUID) ([]domain.Promotion, error)
	UpdatePromotion(ctx context.Context, p *domain.Promotion) error
	SoftDeletePromotion(ctx context.Context, venueID, id uuid.UUID) error
	// RecordRedemption appends a redemption and bumps the promotion's used_count.
	RecordRedemption(ctx context.Context, r *domain.PromotionRedemption) error
	CountRedemptionsForGuest(ctx context.Context, promotionID, guestID uuid.UUID) (int, error)

	// Rewards ledger + points balance (maintained together in one Tx).
	AppendReward(ctx context.Context, r *domain.GuestReward) error
	ListRewards(ctx context.Context, venueID, guestID uuid.UUID, limit int) ([]domain.GuestReward, error)

	// Per-guest program progress (stamp counters).
	GetProgress(ctx context.Context, guestID, programID uuid.UUID) (int, error)
	SetProgress(ctx context.Context, venueID, guestID, programID uuid.UUID, counter int) error

	// Per-venue lifecycle settings.
	GetSettings(ctx context.Context, venueID uuid.UUID) (*domain.LifecycleConfig, error)
	SaveSettings(ctx context.Context, venueID uuid.UUID, cfg domain.LifecycleConfig) error
}

// PackageRepository persists subscription packages and their feature membership.
// Reads populate the package's Features from the package_features join.
type PackageRepository interface {
	Create(ctx context.Context, p *domain.Package) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Package, error)
	GetByKey(ctx context.Context, key string) (*domain.Package, error)
	List(ctx context.Context) ([]domain.Package, error)
	Update(ctx context.Context, p *domain.Package) error
	SoftDelete(ctx context.Context, id uuid.UUID) error

	// AddFeature adds one optional feature to a package (idempotent).
	AddFeature(ctx context.Context, packageID uuid.UUID, feature domain.Feature) error
	// RemoveFeature removes one optional feature from a package (idempotent).
	RemoveFeature(ctx context.Context, packageID uuid.UUID, feature domain.Feature) error
	// ListFeatures returns the optional features of a package.
	ListFeatures(ctx context.Context, packageID uuid.UUID) ([]domain.Feature, error)
}

// SubscriptionRepository persists one subscription per venue plus its per-venue
// grant/revoke override layer.
type SubscriptionRepository interface {
	Create(ctx context.Context, s *domain.Subscription) error
	GetByVenue(ctx context.Context, venueID uuid.UUID) (*domain.Subscription, error)
	List(ctx context.Context) ([]domain.Subscription, error)
	Update(ctx context.Context, s *domain.Subscription) error
	CountByPackage(ctx context.Context, packageID uuid.UUID) (int, error)
}

// ProvisioningRepository persists the control-plane state of a venue's dedicated
// (isolated) deployment.
type ProvisioningRepository interface {
	Get(ctx context.Context, venueID uuid.UUID) (*domain.Provisioning, error)
	Upsert(ctx context.Context, p *domain.Provisioning) error
	List(ctx context.Context) ([]domain.Provisioning, error)
}

// WaiterCallRepository persists guest "call a waiter" requests raised from a
// table's QR, and the distribution engine's assignment of them.
type WaiterCallRepository interface {
	Create(ctx context.Context, c *domain.WaiterCall) error
	GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.WaiterCall, error)
	// List returns the venue's calls; when activeOnly, only pending/acknowledged.
	List(ctx context.Context, venueID uuid.UUID, activeOnly bool) ([]domain.WaiterCall, error)
	// ListForWaiter returns a waiter's active calls (pending/acknowledged).
	ListForWaiter(ctx context.Context, venueID, waiterID uuid.UUID) ([]domain.WaiterCall, error)
	SetStatus(ctx context.Context, venueID, id uuid.UUID, status domain.WaiterCallStatus, at time.Time) error
}
