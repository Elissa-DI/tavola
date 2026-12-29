// Package notification provides a single, reusable entry point for sending
// messages across channels (email, SMS, in-app). Other services depend on the
// Notifier interface and never talk to a channel directly.
package notification

import (
	"context"
	"encoding/json"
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

	// WebLink and MobileLink ride along with the in-app channel so a click on
	// the notification can route to the right screen. WebLink is a path in the
	// staff web app (e.g. "/orders/<id>"); MobileLink is a deep link for the
	// future client mobile app (e.g. "tavola://orders/<id>"). Both optional.
	WebLink    *string
	MobileLink *string

	// Attachments ride along with the email channel (e.g. a PDF receipt).
	Attachments []email.Attachment
}

// Notifier sends notifications. It is the stable dependency other services use.
type Notifier interface {
	Notify(ctx context.Context, req Request) error
}

// Broadcaster pushes a live JSON frame to a user's open real-time connections.
// The realtime hub implements it. It is optional: when unset, in-app
// notifications are still persisted, they are simply not pushed live.
type Broadcaster interface {
	Broadcast(userID uuid.UUID, payload []byte)
}

// Pusher sends an in-app notification to its owner's phones as well. It must not
// block: it is called while the change that caused the notification is handled.
type Pusher interface {
	Push(item domain.InAppNotification)
}

// wsFrame is the envelope pushed over the real-time channel.
type wsFrame struct {
	Type string                    `json:"type"`
	Data *domain.InAppNotification `json:"data"`
}

// Dispatcher is the default Notifier. It records every attempt in the
// notification log and delivers per channel, failing soft: a channel error is
// logged and recorded but does not abort the other channels.
type Dispatcher struct {
	emailSender email.Sender
	smsSender   sms.Sender
	repo        repository.NotificationRepository
	broadcaster Broadcaster
	pusher      Pusher
}

// NewDispatcher constructs a Dispatcher. Any sender may be nil to disable that
// channel (its sends are recorded as failed with a clear reason).
func NewDispatcher(e email.Sender, s sms.Sender, repo repository.NotificationRepository) *Dispatcher {
	return &Dispatcher{emailSender: e, smsSender: s, repo: repo}
}

// SetBroadcaster wires a real-time broadcaster so new in-app notifications are
// pushed live to connected users. Optional and fail-soft: with none set (or a
// nil hub), notifications are still persisted. Called once at startup.
func (d *Dispatcher) SetBroadcaster(b Broadcaster) { d.broadcaster = b }

// SetPusher wires push notifications to phones. Optional. Called once at startup.
func (d *Dispatcher) SetPusher(p Pusher) { d.pusher = p }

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
		item := &domain.InAppNotification{
			ID:             uuid.New(),
			NotificationID: &rec.ID,
			VenueID:        *req.VenueID,
			UserID:         *req.UserID,
			Kind:           req.Template,
			Title:          req.Subject,
			Body:           req.Body,
			WebLink:        req.WebLink,
			MobileLink:     req.MobileLink,
			Metadata:       req.Metadata,
			CreatedAt:      time.Now().UTC(),
		}
		if err := d.repo.InsertInApp(ctx, item); err != nil {
			return err
		}
		d.broadcast(item)
		if d.pusher != nil {
			d.pusher.Push(*item)
		}
		return nil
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

// broadcast pushes a freshly persisted in-app notification to the user's live
// connections. Fail-soft: no broadcaster, a marshal error, or a user with no
// open connection are all silent no-ops that never affect persistence.
func (d *Dispatcher) broadcast(item *domain.InAppNotification) {
	if d.broadcaster == nil {
		return
	}
	payload, err := json.Marshal(wsFrame{Type: "notification", Data: item})
	if err != nil {
		log.Warn().Err(err).Msg("notification: failed to marshal realtime frame")
		return
	}
	d.broadcaster.Broadcast(item.UserID, payload)
}
