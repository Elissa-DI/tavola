package repository

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// GuestTarget is where the news of one guest order goes.
type GuestTarget struct {
	Tokens      []string
	VenueSlug   string
	PublicToken string
}

// PushDeviceRepository persists the phones that receive push notifications.
type PushDeviceRepository interface {
	// SaveStaff registers a phone for a live session, taking it from whoever had
	// it before. It returns ErrUnauthorized when the session has ended.
	SaveStaff(ctx context.Context, d domain.StaffPushDevice) error
	// DeleteStaff removes a phone if it belongs to the user.
	DeleteStaff(ctx context.Context, userID uuid.UUID, token string) error
	// StaffTokens returns the phones on which the user is still signed in.
	StaffTokens(ctx context.Context, venueID, userID uuid.UUID) ([]string, error)

	// SaveGuest makes a phone follow the order with this tracking token, instead
	// of any order it followed before. It returns ErrNotFound for an unknown order
	// and ErrConflict when MaxGuestDevices phones follow it already.
	SaveGuest(ctx context.Context, slug, orderToken string, d domain.PushDevice) error
	// GuestTarget returns the phones that follow an order placed by a guest.
	GuestTarget(ctx context.Context, orderID uuid.UUID) (GuestTarget, error)
	// ClaimOutNews marks tickets as announced to the guest and returns those that
	// were not announced before.
	ClaimOutNews(ctx context.Context, ticketIDs []uuid.UUID) ([]uuid.UUID, error)

	// DeleteDead removes phones the push service no longer knows, unless they
	// registered again after seenBefore.
	DeleteDead(ctx context.Context, tokens []string, seenBefore time.Time) error
}
