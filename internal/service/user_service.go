package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
	"github.com/Elissa-DI/tavola/pkg/secret"
)

// UserService manages staff accounts within a venue: an owner or manager creates
// staff with a temporary password and assigns roles.
type UserService struct {
	users    repository.UserRepository
	roles    repository.RoleRepository
	tx       repository.Tx
	notifier notification.Notifier
	cfg      *config.Config
}

// NewUserService constructs a UserService.
func NewUserService(
	users repository.UserRepository,
	roles repository.RoleRepository,
	tx repository.Tx,
	notifier notification.Notifier,
	cfg *config.Config,
) *UserService {
	return &UserService{users: users, roles: roles, tx: tx, notifier: notifier, cfg: cfg}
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

// CreateStaffResult returns the created user and the one-time temporary password.
type CreateStaffResult struct {
	User         *domain.User `json:"user"`
	TempPassword string       `json:"temp_password"`
}

// CreateStaff provisions a staff account with a temporary password and the given
// roles, then emails the credentials to the new user.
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
	tempPw, err := secret.TempPassword()
	if err != nil {
		return nil, err
	}
	pwHash, err := hash.Password(tempPw)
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

	if s.notifier != nil {
		vid := in.VenueID
		uid := user.ID
		body := fmt.Sprintf(
			"<p>An account has been created for you.</p>"+
				"<p>Temporary password: <strong>%s</strong></p>"+
				"<p>Sign in and change it right away.</p>", tempPw)
		_ = s.notifier.Notify(ctx, notification.Request{
			VenueID:  &vid,
			UserID:   &uid,
			Channels: []domain.NotificationChannel{domain.ChannelEmail},
			Email:    user.Email,
			Subject:  "Your account is ready",
			Body:     body,
			Template: "staff_invite",
		})
	}
	return &CreateStaffResult{User: user, TempPassword: tempPw}, nil
}

// List returns the venue's staff.
func (s *UserService) List(ctx context.Context, venueID uuid.UUID) ([]domain.User, error) {
	return s.users.ListByVenue(ctx, venueID)
}

// SetStatus enables or disables a staff account.
func (s *UserService) SetStatus(ctx context.Context, venueID, userID uuid.UUID, status domain.UserStatus) error {
	user, err := s.users.GetByID(ctx, venueID, userID)
	if err != nil {
		return err
	}
	user.Status = status
	return s.users.Update(ctx, user)
}

// Remove soft-deletes a staff account.
func (s *UserService) Remove(ctx context.Context, venueID, userID uuid.UUID) error {
	return s.users.SoftDelete(ctx, venueID, userID)
}
