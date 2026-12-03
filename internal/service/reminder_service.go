package service

import (
	"context"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// ReminderService nudges users who were issued a temporary password but have not
// changed it. It is invoked on a schedule (see internal/scheduler). In a
// multi-instance production deployment this should run from a single leader or a
// real cron, not in every replica — documented in the roadmap.
type ReminderService struct {
	users    repository.UserRepository
	notifier notification.Notifier
	mail     *email.Builder
	cfg      *config.Config
}

// NewReminderService constructs a ReminderService.
func NewReminderService(users repository.UserRepository, notifier notification.Notifier, mail *email.Builder, cfg *config.Config) *ReminderService {
	return &ReminderService{users: users, notifier: notifier, mail: mail, cfg: cfg}
}

// RunTempPasswordReminders finds accounts whose temporary password is still
// unchanged past the grace window and sends each a reminder. Returns the number
// of reminders dispatched.
func (s *ReminderService) RunTempPasswordReminders(ctx context.Context) (int, error) {
	cutoff := time.Now().Add(-s.cfg.Auth.TempPasswordGrace)
	users, err := s.users.StaleTempPasswords(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	sent := 0
	for i := range users {
		u := users[i]
		if s.notifier == nil {
			continue
		}
		vid := u.VenueID
		uid := u.ID
		plain := "You still have a temporary password on your account. " +
			"For your security, please sign in and set a new password."
		html := ""
		if s.mail != nil {
			html = s.mail.Render(
				s.mail.Heading("Set a new password") +
					s.mail.Paragraph(plain) +
					s.mail.Button("Set your password", s.cfg.Auth.AppBaseURL+"/forgot-password"))
		}
		if err := s.notifier.Notify(ctx, notification.Request{
			VenueID:  &vid,
			UserID:   &uid,
			Channels: []domain.NotificationChannel{domain.ChannelEmail, domain.ChannelInApp},
			Email:    u.Email,
			Subject:  "Please change your temporary password",
			Body:     plain,
			HTMLBody: html,
			Template: "temp_password_reminder",
		}); err != nil {
			log.Warn().Err(err).Str("user", u.ID.String()).Msg("temp-password reminder failed")
			continue
		}
		sent++
	}
	if sent > 0 {
		log.Info().Int("count", sent).Msg("temp-password reminders sent")
	}
	return sent, nil
}
