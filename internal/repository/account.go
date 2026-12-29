package repository

import (
	"context"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// AccountRepository covers what a user changes about their own account: name,
// sign-in address, and leaving the venue.
type AccountRepository interface {
	UpdateName(ctx context.Context, venueID, userID uuid.UUID, first, last string) error
	// EmailTaken reports whether any account at the venue, removed ones included,
	// holds the address.
	EmailTaken(ctx context.Context, venueID uuid.UUID, email string) (bool, error)

	// ReplaceEmailChange stores a request, dropping the user's previous one.
	ReplaceEmailChange(ctx context.Context, r *domain.EmailChangeRequest) error
	// PendingEmailChange returns the user's open request, or ErrNotFound.
	PendingEmailChange(ctx context.Context, userID uuid.UUID) (*domain.EmailChangeRequest, error)
	DeleteEmailChange(ctx context.Context, userID uuid.UUID) error
	// ConsumeEmailChange removes and returns an unexpired request, so a link works
	// once even when opened twice at the same moment. Run it in the Tx that
	// applies the change.
	ConsumeEmailChange(ctx context.Context, tokenHash string) (*domain.EmailChangeRequest, error)
	// SetVerifiedEmail replaces the sign-in address with a verified one.
	SetVerifiedEmail(ctx context.Context, userID uuid.UUID, email string) error

	// OtherActiveOwners counts the venue's working owners besides userID.
	OtherActiveOwners(ctx context.Context, venueID, userID uuid.UUID) (int, error)
}
