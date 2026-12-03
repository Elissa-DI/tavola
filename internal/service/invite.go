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

// Inviter issues password-setup / password-reset links and sends them as
// branded emails. It is the single place that turns "this user needs to set a
// password" into a tokenised link — used by admin account creation (invite) and
// by the self-service forgot-password flow. Temporary passwords are never
// emailed: the account is created with an unguessable random password the user
// never learns, and the user sets their own password through the link.
type Inviter struct {
	resets   repository.PasswordResetRepository
	notifier notification.Notifier
	mail     *email.Builder
	cfg      *config.Config
}

// NewInviter constructs an Inviter.
func NewInviter(resets repository.PasswordResetRepository, notifier notification.Notifier, mail *email.Builder, cfg *config.Config) *Inviter {
	return &Inviter{resets: resets, notifier: notifier, mail: mail, cfg: cfg}
}

// SendSetup emails a new user a "set your password" link (invite). The link
// lives longer than a reset link so a newly provisioned user has time to act.
func (i *Inviter) SendSetup(ctx context.Context, user *domain.User, venueName string) error {
	return i.send(ctx, user, venueName, i.cfg.Auth.InviteTokenTTL,
		"Welcome — set your password",
		fmt.Sprintf("An account has been created for you at %s. "+
			"To get started, set your password using the button below.", venueName),
		"Set your password")
}

// SendReset emails an existing user a password-reset link (forgot-password).
func (i *Inviter) SendReset(ctx context.Context, user *domain.User, venueName string) error {
	return i.send(ctx, user, venueName, i.cfg.Auth.ResetTokenTTL,
		"Reset your password",
		fmt.Sprintf("A password reset was requested for your %s account. "+
			"Use the button below to choose a new password.", venueName),
		"Reset your password")
}

func (i *Inviter) send(ctx context.Context, user *domain.User, venueName string, ttl time.Duration, heading, intro, button string) error {
	raw, err := secret.Token(32)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := i.resets.Create(ctx, &domain.PasswordResetToken{
		ID:        uuid.New(),
		UserID:    user.ID,
		TokenHash: hashToken(raw),
		ExpiresAt: now.Add(ttl),
		CreatedAt: now,
	}); err != nil {
		return err
	}
	if i.notifier == nil {
		return nil
	}
	link := fmt.Sprintf("%s/reset-password?token=%s", i.cfg.Auth.AppBaseURL, raw)
	inner := i.mail.Heading(heading) +
		i.mail.Paragraph(intro) +
		i.mail.Button(button, link) +
		i.mail.Muted(fmt.Sprintf("This link expires in %s. If you did not expect this email, you can ignore it.", ttl))
	plain := fmt.Sprintf("%s\n\n%s\n%s\n\n(This link expires in %s.)", heading, intro, link, ttl)

	vid := user.VenueID
	uid := user.ID
	return i.notifier.Notify(ctx, notification.Request{
		VenueID:  &vid,
		UserID:   &uid,
		Channels: []domain.NotificationChannel{domain.ChannelEmail},
		Email:    user.Email,
		Subject:  heading,
		Body:     plain,
		HTMLBody: i.mail.Render(inner),
		Template: "password_setup",
	})
}
