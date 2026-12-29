package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/secret"
)

// emailChangeTTL is how long the link sent to a new address stays valid.
const emailChangeTTL = 24 * time.Hour

// ownerLock makes everything that can cost a venue an owner take turns.
// repository.PlatformUserRepository implements it.
type ownerLock interface {
	LockActiveOwners(ctx context.Context, venueID uuid.UUID) ([]uuid.UUID, error)
}

// AccountDeps are the collaborators of AccountService.
type AccountDeps struct {
	Users         repository.UserRepository
	Sessions      repository.SessionRepository
	Roles         repository.RoleRepository
	Venues        repository.VenueRepository
	Accounts      repository.AccountRepository
	Owners        ownerLock
	Identities    repository.UserIdentityRepository
	Resets        repository.PasswordResetRepository
	Verifications repository.EmailVerificationRepository
	Tx            repository.Tx
	Reauth        *Reauthenticator
	Inviter       *Inviter
	Notifier      notification.Notifier
	Mail          *email.Builder
	AppBaseURL    string
}

// AccountService provides a user's self-service account operations: profile and
// sign-in address, their own sessions, and deleting their account.
type AccountService struct{ AccountDeps }

// NewAccountService constructs an AccountService.
func NewAccountService(d AccountDeps) *AccountService { return &AccountService{d} }

// --- profile ---

// Profile is everything the signed-in user sees about their own account.
type Profile struct {
	User         *domain.User          `json:"user"`
	Venue        *domain.Venue         `json:"venue"`
	Roles        []string              `json:"roles"`
	MemberSince  time.Time             `json:"member_since"`
	HasPassword  bool                  `json:"has_password"`
	PendingEmail string                `json:"pending_email,omitempty"`
	Identities   []domain.UserIdentity `json:"identities"`
	// IsLastOwner means the account cannot be deleted until someone else can run
	// the venue.
	IsLastOwner bool `json:"is_last_owner"`
}

// Profile returns the user's own account.
func (s *AccountService) Profile(ctx context.Context, venueID, userID uuid.UUID) (*Profile, error) {
	user, err := s.Users.GetByID(ctx, venueID, userID)
	if err != nil {
		return nil, err
	}
	venue, err := s.Venues.GetByID(ctx, venueID)
	if err != nil {
		return nil, err
	}
	roles, err := s.Roles.RolesForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	identities, err := s.Identities.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	p := &Profile{
		User: user, Venue: venue, Roles: []string{}, MemberSince: user.CreatedAt,
		HasPassword: user.HasUsablePassword(), Identities: identities,
	}
	for _, r := range roles {
		p.Roles = append(p.Roles, r.Name)
	}
	if p.IsLastOwner, err = s.isLastOwner(ctx, venueID, userID, roles); err != nil {
		return nil, err
	}
	pending, err := s.Accounts.PendingEmailChange(ctx, userID)
	switch {
	case err == nil:
		p.PendingEmail = pending.NewEmail
	case !errors.Is(err, domain.ErrNotFound):
		return nil, err
	}
	return p, nil
}

// UpdateName changes the user's own first and last name.
func (s *AccountService) UpdateName(ctx context.Context, venueID, userID uuid.UUID, first, last string) (*Profile, error) {
	first, last = strings.TrimSpace(first), strings.TrimSpace(last)
	if first == "" {
		return nil, fmt.Errorf("%w: first name is required", domain.ErrInvalidInput)
	}
	if err := s.Accounts.UpdateName(ctx, venueID, userID, first, last); err != nil {
		return nil, err
	}
	return s.Profile(ctx, venueID, userID)
}

// --- email change ---

// RequestEmailChange starts moving the account to a new address. The current
// address keeps working, and is warned, until the link sent to the new one is
// opened.
func (s *AccountService) RequestEmailChange(ctx context.Context, venueID, userID uuid.UUID, newEmail, password string) error {
	user, err := s.Users.GetByID(ctx, venueID, userID)
	if err != nil {
		return err
	}
	// The password comes first so the answer about the address is only given to
	// the account's owner.
	if err := s.Reauth.Password(ctx, user, password); err != nil {
		return err
	}
	newEmail = strings.ToLower(strings.TrimSpace(newEmail))
	if strings.EqualFold(newEmail, user.Email) {
		return fmt.Errorf("%w: that is already your email address", domain.ErrInvalidInput)
	}
	taken, err := s.Accounts.EmailTaken(ctx, venueID, newEmail)
	if err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("%w: another account at this venue uses that email address", domain.ErrConflict)
	}
	raw, err := secret.Token(32)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := s.Accounts.ReplaceEmailChange(ctx, &domain.EmailChangeRequest{
		ID: uuid.New(), UserID: userID, NewEmail: newEmail, TokenHash: hashToken(raw),
		ExpiresAt: now.Add(emailChangeTTL), CreatedAt: now,
	}); err != nil {
		return err
	}
	link := fmt.Sprintf("%s/verify-email?token=%s", s.AppBaseURL, raw)
	if err := s.mail(ctx, user, newEmail, "email_change_verify", "Confirm your new email address",
		"Use the button below to make this the address you sign in to Tavola with. "+
			"Until you do, your current address keeps working.",
		"Confirm new email", link, "This link expires in 24 hours. If you did not ask for this, ignore this email."); err != nil {
		return fmt.Errorf("sending email change link: %w", err)
	}
	_ = s.mail(ctx, user, user.Email, "email_change_notice", "Your email address is about to change",
		fmt.Sprintf("Someone signed in to your account asked to change its email address to %s. "+
			"It changes when that address is confirmed.", newEmail),
		"Reset your password", s.AppBaseURL+"/forgot-password",
		"If this was not you, reset your password now. That also cancels the change.")
	return nil
}

// CancelEmailChange drops the open request, making its link useless.
func (s *AccountService) CancelEmailChange(ctx context.Context, userID uuid.UUID) error {
	return s.Accounts.DeleteEmailChange(ctx, userID)
}

// ConfirmEmailChange applies the change behind a link. It returns
// ErrUnauthorized for a link that is unknown, used, expired or cancelled.
func (s *AccountService) ConfirmEmailChange(ctx context.Context, rawToken string) (string, error) {
	var user *domain.User
	var req *domain.EmailChangeRequest
	err := s.Tx.WithTx(ctx, func(ctx context.Context) error {
		var err error
		if req, err = s.Accounts.ConsumeEmailChange(ctx, hashToken(rawToken)); err != nil {
			return err
		}
		if user, err = s.Users.GetByIDUnscoped(ctx, req.UserID); err != nil {
			return err
		}
		// A password set after the request means the owner took the account back.
		if blocked(user) || (user.PasswordChangedAt != nil && user.PasswordChangedAt.After(req.CreatedAt)) {
			return domain.ErrNotFound
		}
		if err := s.Accounts.SetVerifiedEmail(ctx, user.ID, req.NewEmail); err != nil {
			return err
		}
		// Links already sent to the old address must stop working.
		if err := s.Resets.DeleteForUser(ctx, user.ID); err != nil {
			return err
		}
		return s.Verifications.DeleteForUser(ctx, user.ID)
	})
	if errors.Is(err, domain.ErrNotFound) {
		return "", domain.ErrUnauthorized
	}
	if errors.Is(err, domain.ErrConflict) {
		return "", fmt.Errorf("%w: another account at this venue uses that email address", domain.ErrConflict)
	}
	if err != nil {
		return "", err
	}
	_ = s.mail(ctx, user, user.Email, "email_changed", "Your email address was changed",
		fmt.Sprintf("Your Tavola account now signs in with %s. This address no longer works.", req.NewEmail),
		"", "", "If this was not you, contact your venue's owner or Tavola support at once.")
	return req.NewEmail, nil
}

// SendPasswordSetup emails the user a link to choose a password. It is the way
// forward for someone who has only signed in with Google or Apple.
func (s *AccountService) SendPasswordSetup(ctx context.Context, venueID, userID uuid.UUID) error {
	user, err := s.Users.GetByID(ctx, venueID, userID)
	if err != nil {
		return err
	}
	if user.HasUsablePassword() {
		return fmt.Errorf("%w: you already have a password", domain.ErrInvalidInput)
	}
	venue, err := s.Venues.GetByID(ctx, venueID)
	if err != nil {
		return err
	}
	return s.Inviter.SendReset(ctx, user, venue.Name)
}

// mail sends one branded message to an address of the user's.
func (s *AccountService) mail(ctx context.Context, user *domain.User, to, template, heading, text, button, link, note string) error {
	html := s.Mail.Heading(heading) + s.Mail.Paragraph(text)
	plain := heading + "\n\n" + text
	if button != "" {
		html += s.Mail.Button(button, link)
		plain += "\n\n" + link
	}
	html += s.Mail.Muted(note)
	vid, uid := user.VenueID, user.ID
	err := s.Notifier.Notify(ctx, notification.Request{
		VenueID: &vid, UserID: &uid, Channels: []domain.NotificationChannel{domain.ChannelEmail},
		Email: to, Subject: heading, Body: plain + "\n\n" + note, HTMLBody: s.Mail.Render(html), Template: template,
	})
	if err != nil {
		log.Warn().Err(err).Str("template", template).Str("user", uid.String()).Msg("account email failed")
	}
	return err
}

// --- sessions ---

// SessionView is a session annotated with whether it is the caller's current one.
type SessionView struct {
	domain.Session
	Current bool `json:"current"`
	Active  bool `json:"active"`
}

// ListSessions returns the user's sessions, marking the current one.
func (s *AccountService) ListSessions(ctx context.Context, userID, currentSession uuid.UUID) ([]SessionView, error) {
	sessions, err := s.Sessions.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]SessionView, 0, len(sessions))
	for _, sess := range sessions {
		out = append(out, SessionView{
			Session: sess,
			Current: sess.ID == currentSession,
			Active:  sess.IsActive(),
		})
	}
	return out, nil
}

// RevokeSession revokes one of the user's own sessions. It verifies ownership so
// a user cannot revoke another user's session by guessing an id.
func (s *AccountService) RevokeSession(ctx context.Context, userID, sessionID uuid.UUID) error {
	sess, err := s.Sessions.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess.UserID != userID {
		return domain.ErrNotFound
	}
	return s.Sessions.Revoke(ctx, sessionID)
}

// RevokeOtherSessions revokes every session except the caller's current one
// ("log out everywhere else").
func (s *AccountService) RevokeOtherSessions(ctx context.Context, userID, currentSession uuid.UUID) error {
	return s.Sessions.RevokeAllForUserExcept(ctx, userID, currentSession)
}

// --- deletion ---

// DeleteAccount soft-deletes the account and revokes all sessions, after the
// user has proved who they are again. The last active owner is refused.
//
// Full right-to-erasure (anonymization across every table that stores this
// user's data) is specified in docs/PERFECTIONISM_LEVEL_1.md and is NOT done
// here. Do not represent this as erasure.
func (s *AccountService) DeleteAccount(ctx context.Context, venueID, userID uuid.UUID, password, code string) error {
	user, err := s.Users.GetByID(ctx, venueID, userID)
	if err != nil {
		return err
	}
	if err := s.Reauth.PasswordAndMFA(ctx, user, password, code); err != nil {
		return err
	}
	err = s.Tx.WithTx(ctx, func(ctx context.Context) error {
		// Two owners leaving at the same moment must not both see the other.
		// The count below reads again after the wait, so it sees what they did.
		if _, err := s.Owners.LockActiveOwners(ctx, venueID); err != nil {
			return err
		}
		roles, err := s.Roles.RolesForUser(ctx, userID)
		if err != nil {
			return err
		}
		last, err := s.isLastOwner(ctx, venueID, userID, roles)
		if err != nil {
			return err
		}
		if last {
			return domain.ErrLastOwner
		}
		if err := s.Users.SoftDelete(ctx, venueID, userID); err != nil {
			return err
		}
		if err := s.Accounts.DeleteEmailChange(ctx, userID); err != nil {
			return err
		}
		if err := s.Resets.DeleteForUser(ctx, userID); err != nil {
			return err
		}
		return s.Sessions.RevokeAllForUser(ctx, userID)
	})
	if err != nil {
		return err
	}
	_ = s.mail(ctx, user, user.Email, "account_deleted", "Your account was deleted",
		"Your Tavola account is closed and every device has been signed out.", "", "",
		"If this was not you, contact your venue's owner at once. They can arrange for it to be restored.")
	return nil
}

func (s *AccountService) isLastOwner(ctx context.Context, venueID, userID uuid.UUID, roles []domain.Role) (bool, error) {
	owner := false
	for _, r := range roles {
		owner = owner || (r.IsSystem && r.Name == "Owner")
	}
	if !owner {
		return false, nil
	}
	others, err := s.Accounts.OtherActiveOwners(ctx, venueID, userID)
	return others == 0, err
}
