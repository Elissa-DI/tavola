package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
	"github.com/Elissa-DI/tavola/pkg/secret"
)

// UserService manages staff accounts within a venue: an owner or manager creates
// staff, who then set their own password via an emailed link, and assigns roles.
type UserService struct {
	users    repository.UserRepository
	sessions repository.SessionRepository
	roles    repository.RoleRepository
	venues   repository.VenueRepository
	tx       repository.Tx
	inviter  *Inviter
}

// NewUserService constructs a UserService.
func NewUserService(
	users repository.UserRepository,
	sessions repository.SessionRepository,
	roles repository.RoleRepository,
	venues repository.VenueRepository,
	tx repository.Tx,
	inviter *Inviter,
) *UserService {
	return &UserService{users: users, sessions: sessions, roles: roles, venues: venues, tx: tx, inviter: inviter}
}

// CreateStaffInput describes a new staff member.
type CreateStaffInput struct {
	VenueID   uuid.UUID
	InvitedBy uuid.UUID
	Email     string
	FirstName string
	LastName  string
	RoleIDs   []uuid.UUID
}

// CreateStaffResult returns the created user. No password is returned or
// emailed: the staff member receives a "set your password" link.
type CreateStaffResult struct {
	User *domain.User `json:"user"`
}

// CreateStaff provisions a staff account with an unguessable random password the
// user never learns, assigns roles, and emails a set-password link.
func (s *UserService) CreateStaff(ctx context.Context, in CreateStaffInput) (*CreateStaffResult, error) {
	if strings.TrimSpace(in.Email) == "" {
		return nil, fmt.Errorf("%w: email is required", domain.ErrInvalidInput)
	}
	// Validate every role belongs to this venue before creating anything.
	for _, rid := range in.RoleIDs {
		if _, err := s.roles.GetByID(ctx, in.VenueID, rid); err != nil {
			return nil, fmt.Errorf("%w: role %s is not valid for this venue", domain.ErrInvalidInput, rid)
		}
	}
	randomPw, err := secret.TempPassword()
	if err != nil {
		return nil, err
	}
	pwHash, err := hash.Password(randomPw)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	invitedBy := in.InvitedBy
	user := &domain.User{
		BaseEntity:         domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:            in.VenueID,
		Email:              strings.ToLower(strings.TrimSpace(in.Email)),
		PasswordHash:       pwHash,
		FirstName:          in.FirstName,
		LastName:           in.LastName,
		Status:             domain.UserInvited,
		MustChangePassword: true,
		InvitedBy:          &invitedBy,
	}
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.users.Create(ctx, user); err != nil {
			return err
		}
		for _, rid := range in.RoleIDs {
			if err := s.roles.AssignToUser(ctx, user.ID, rid); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Email a set-password link. Best-effort: delivery failure is logged by the
	// dispatcher and does not fail account creation.
	if s.inviter != nil {
		venueName := ""
		if v, verr := s.venues.GetByID(ctx, in.VenueID); verr == nil {
			venueName = v.Name
		}
		_ = s.inviter.SendSetup(ctx, user, venueName)
	}
	return &CreateStaffResult{User: user}, nil
}

// List returns the venue's staff.
func (s *UserService) List(ctx context.Context, venueID uuid.UUID) ([]domain.User, error) {
	return s.users.ListByVenue(ctx, venueID)
}

// SetStatus enables or disables a staff account. Disabling signs the person out
// everywhere, so access ends now and not when their token expires.
func (s *UserService) SetStatus(ctx context.Context, venueID, userID uuid.UUID, status domain.UserStatus) error {
	user, err := s.users.GetByID(ctx, venueID, userID)
	if err != nil {
		return err
	}
	user.Status = status
	if err := s.users.Update(ctx, user); err != nil {
		return err
	}
	if blocked(user) {
		return s.sessions.RevokeAllForUser(ctx, userID)
	}
	return nil
}

// Remove soft-deletes a staff account and signs the person out everywhere.
func (s *UserService) Remove(ctx context.Context, venueID, userID uuid.UUID) error {
	if err := s.users.SoftDelete(ctx, venueID, userID); err != nil {
		return err
	}
	return s.sessions.RevokeAllForUser(ctx, userID)
}
