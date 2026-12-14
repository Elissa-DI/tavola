// Package notification provides a single, reusable entry point for sending
// messages across channels (email, SMS, in-app). Other services depend on the
// Notifier interface and never talk to a channel directly.
package notification

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/internal/sms"
)

// Request describes one notification to deliver on one or more channels. The
// same request can fan out to email, SMS and the in-app feed at once.
type Request struct {
	VenueID  *uuid.UUID
	UserID   *uuid.UUID // staff recipient (required for the in-app channel)
	Channels []domain.NotificationChannel

	Email string // recipient address, for the email channel
	Phone string // recipient number, for the SMS channel

	Subject  string // email subject / in-app title
	Body     string // plain body used for SMS and the in-app feed
	HTMLBody string // optional rich HTML body for the email channel; falls back to Body
	Template string // optional template name, for the audit log
	Metadata map[string]any

	// Attachments ride along with the email channel (e.g. a PDF receipt).
	Attachments []email.Attachment
}

// Notifier sends notifications. It is the stable dependency other services use.
type Notifier interface {
	Notify(ctx context.Context, req Request) error
}

// Dispatcher is the default Notifier. It records every attempt in the
// notification log and delivers per channel, failing soft: a channel error is
// logged and recorded but does not abort the other channels.
type Dispatcher struct {
	emailSender email.Sender
	smsSender   sms.Sender
	repo        repository.NotificationRepository
}

// NewDispatcher constructs a Dispatcher. Any sender may be nil to disable that
// channel (its sends are recorded as failed with a clear reason).
func NewDispatcher(e email.Sender, s sms.Sender, repo repository.NotificationRepository) *Dispatcher {
	return &Dispatcher{emailSender: e, smsSender: s, repo: repo}
}

var _ Notifier = (*Dispatcher)(nil)

// Notify delivers req across its channels.
func (d *Dispatcher) Notify(ctx context.Context, req Request) error {
	var firstErr error
	for _, ch := range req.Channels {
		if err := d.deliver(ctx, ch, req); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (d *Dispatcher) deliver(ctx context.Context, ch domain.NotificationChannel, req Request) error {
	rec := &domain.Notification{
		ID:        uuid.New(),
		VenueID:   req.VenueID,
		UserID:    req.UserID,
		Channel:   ch,
		Template:  req.Template,
		Subject:   req.Subject,
		Body:      req.Body,
		Status:    domain.NotifPending,
		Metadata:  req.Metadata,
		CreatedAt: time.Now().UTC(),
	}
	switch ch {
	case domain.ChannelEmail:
		rec.Recipient = req.Email
	case domain.ChannelSMS:
		rec.Recipient = req.Phone
	}

	if d.repo != nil {
		if err := d.repo.Insert(ctx, rec); err != nil {
			log.Error().Err(err).Msg("notification: failed to record attempt")
		}
	}

	err := d.send(ctx, ch, req, rec)
	d.finalize(ctx, rec, err)
	return err
}

func (d *Dispatcher) send(ctx context.Context, ch domain.NotificationChannel, req Request, rec *domain.Notification) error {
	switch ch {
	case domain.ChannelEmail:
		if d.emailSender == nil {
			return errChannelDisabled
		}
		if req.Email == "" {
			return errNoRecipient
		}
		body := req.Body
		if req.HTMLBody != "" {
			body = req.HTMLBody
		}
		if len(req.Attachments) > 0 {
			return d.emailSender.SendWithAttachments(ctx, req.Email, req.Subject, body, req.Attachments)
		}
		return d.emailSender.Send(ctx, req.Email, req.Subject, body)
	case domain.ChannelSMS:
		if d.smsSender == nil {
			return errChannelDisabled
		}
		if req.Phone == "" {
			return errNoRecipient
		}
		return d.smsSender.Send(ctx, req.Phone, req.Body)
	case domain.ChannelInApp:
		if req.UserID == nil || req.VenueID == nil {
			return errNoRecipient
		}
		if d.repo == nil {
			return errChannelDisabled
		}
		return d.repo.InsertInApp(ctx, &domain.InAppNotification{
			ID:             uuid.New(),
			NotificationID: &rec.ID,
			VenueID:        *req.VenueID,
			UserID:         *req.UserID,
			Title:          req.Subject,
			Body:           req.Body,
			CreatedAt:      time.Now().UTC(),
		})
	default:
		return errUnknownChannel
	}
}

func (d *Dispatcher) finalize(ctx context.Context, rec *domain.Notification, sendErr error) {
	if d.repo == nil {
		return
	}
	if sendErr != nil {
		_ = d.repo.MarkFailed(ctx, rec.ID, sendErr.Error())
		log.Warn().Str("channel", string(rec.Channel)).Err(sendErr).Msg("notification delivery failed")
		return
	}
	_ = d.repo.MarkSent(ctx, rec.ID)
}
