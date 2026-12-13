package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/secret"
)

// verificationTokenTTL is how long an email-verification link stays valid.
const verificationTokenTTL = 48 * time.Hour

// VerificationService issues and consumes single-use email-verification links.
// Setting a password via invite/reset already proves mailbox control and marks
// the email verified; this service covers the remaining case — a user who wants
// to (re)confirm an address, e.g. after an admin changes it.
type VerificationService struct {
	users    repository.UserRepository
	tokens   repository.EmailVerificationRepository
	notifier notification.Notifier
	mail     *email.Builder
	cfg      *config.Config
}

// NewVerificationService constructs a VerificationService.
func NewVerificationService(
	users repository.UserRepository,
	tokens repository.EmailVerificationRepository,
	notifier notification.Notifier,
	mail *email.Builder,
	cfg *config.Config,
) *VerificationService {
	return &VerificationService{users: users, tokens: tokens, notifier: notifier, mail: mail, cfg: cfg}
}

// Send issues a fresh verification token to the authenticated user and emails a
// branded confirmation link. Prior unused tokens for the user are invalidated.
// It is a no-op (returns nil) when the email is already verified.
func (s *VerificationService) Send(ctx context.Context, venueID, userID uuid.UUID) error {
	user, err := s.users.GetByID(ctx, venueID, userID)
	if err != nil {
		return err
	}
	if user.EmailVerified {
		return nil
	}
	raw, err := secret.Token(32)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	// Replace any outstanding tokens, then issue one.
	_ = s.tokens.DeleteForUser(ctx, user.ID)
	if err := s.tokens.Create(ctx, &domain.EmailVerificationToken{
		ID:        uuid.New(),
		UserID:    user.ID,
		TokenHash: hashToken(raw),
		ExpiresAt: now.Add(verificationTokenTTL),
		CreatedAt: now,
	}); err != nil {
		return err
	}
	if s.notifier == nil {
		return nil
	}
	link := fmt.Sprintf("%s/verify-email?token=%s", s.cfg.Auth.AppBaseURL, raw)
	heading := "Confirm your email address"
	intro := "Please confirm this is your email address by using the button below."
	inner := s.mail.Heading(heading) +
		s.mail.Paragraph(intro) +
		s.mail.Button("Confirm email", link) +
		s.mail.Muted(fmt.Sprintf("This link expires in %s. If you did not expect this email, you can ignore it.", verificationTokenTTL))
	plain := fmt.Sprintf("%s\n\n%s\n%s\n\n(This link expires in %s.)", heading, intro, link, verificationTokenTTL)

	vid := user.VenueID
	uid := user.ID
	return s.notifier.Notify(ctx, notification.Request{
		VenueID:  &vid,
		UserID:   &uid,
		Channels: []domain.NotificationChannel{domain.ChannelEmail},
		Email:    user.Email,
		Subject:  heading,
		Body:     plain,
		HTMLBody: s.mail.Render(inner),
		Template: "email_verification",
	})
}

// Confirm consumes a verification token and marks the user's email verified.
func (s *VerificationService) Confirm(ctx context.Context, rawToken string) error {
	tok, err := s.tokens.GetByHash(ctx, hashToken(rawToken))
	if err != nil {
		return domain.ErrUnauthorized
	}
	if !tok.IsUsable() {
		return domain.ErrUnauthorized
	}
	if err := s.users.SetEmailVerified(ctx, tok.UserID); err != nil {
		return err
	}
	_ = s.tokens.MarkUsed(ctx, tok.ID)
	_ = s.tokens.DeleteForUser(ctx, tok.UserID)
	return nil
}
