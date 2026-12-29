package repository

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// BillingContact is someone told about a plan change.
type BillingContact struct {
	UserID  uuid.UUID
	Email   string
	IsOwner bool // owners get the email as well as the in-app notification
}

// VenueUsage is how much of the metered quotas a venue uses.
type VenueUsage struct {
	Staff    int
	Stations int
}

// BillingRepository persists venue payments for their plan.
type BillingRepository interface {
	// LockVenue serialises plan changes for a venue until the Tx ends.
	LockVenue(ctx context.Context, venueID uuid.UUID) error

	Create(ctx context.Context, p *domain.SubscriptionPayment) error
	Get(ctx context.Context, venueID, id uuid.UUID) (*domain.SubscriptionPayment, error)
	GetByIdempotencyKey(ctx context.Context, venueID uuid.UUID, key string) (*domain.SubscriptionPayment, error)
	// List returns settled and in-flight payments, newest first. Checkouts that
	// were opened and never confirmed are left out.
	List(ctx context.Context, venueID uuid.UUID) ([]domain.SubscriptionPayment, error)
	// ExpirePending closes the venue's unconfirmed checkouts.
	ExpirePending(ctx context.Context, venueID uuid.UUID) error
	// Claim takes a payment for charging: a pending one, or one stuck in
	// processing since before staleBefore. False means somebody else has it.
	Claim(ctx context.Context, venueID, id uuid.UUID, method domain.PaymentMethod, staleBefore time.Time) (bool, error)
	// Finish records the outcome of a claimed payment, once.
	Finish(ctx context.Context, p *domain.SubscriptionPayment) (bool, error)
	// ClaimNotice returns true exactly once per payment.
	ClaimNotice(ctx context.Context, id uuid.UUID) (bool, error)

	Usage(ctx context.Context, venueID uuid.UUID) (VenueUsage, error)
	Contacts(ctx context.Context, venueID uuid.UUID) ([]BillingContact, error)
	// DueVenues lists venues whose paid period, or scheduled change, is due.
	DueVenues(ctx context.Context, now time.Time) ([]uuid.UUID, error)
}
