package domain

import (
	"time"

	"github.com/google/uuid"
)

// NotificationChannel is a delivery channel.
type NotificationChannel string

const (
	ChannelEmail NotificationChannel = "email"
	ChannelSMS   NotificationChannel = "sms"
	ChannelInApp NotificationChannel = "in_app"
)

// NotificationStatus is the delivery state of a notification record.
type NotificationStatus string

const (
	NotifPending NotificationStatus = "pending"
	NotifSent    NotificationStatus = "sent"
	NotifFailed  NotificationStatus = "failed"
)

// Notification is a durable log entry for one dispatch on one channel.
type Notification struct {
	ID        uuid.UUID           `json:"id"`
	VenueID   *uuid.UUID          `json:"venue_id,omitempty"`
	UserID    *uuid.UUID          `json:"user_id,omitempty"`
	Channel   NotificationChannel `json:"channel"`
	Recipient string              `json:"recipient"`
	Template  string              `json:"template"`
	Subject   string              `json:"subject"`
	Body      string              `json:"body"`
	Status    NotificationStatus  `json:"status"`
	Error     string              `json:"error,omitempty"`
	Metadata  map[string]any      `json:"metadata,omitempty"`
	CreatedAt time.Time           `json:"created_at"`
	SentAt    *time.Time          `json:"sent_at,omitempty"`
}

// InAppNotification is an item in a user's in-app feed.
type InAppNotification struct {
	ID             uuid.UUID  `json:"id"`
	NotificationID *uuid.UUID `json:"notification_id,omitempty"`
	VenueID        uuid.UUID  `json:"venue_id"`
	UserID         uuid.UUID  `json:"user_id"`
	// Kind is the notification's template, e.g. "ticket_new". Clients pick the
	// alert sound from it.
	Kind  string `json:"kind,omitempty"`
	Title string `json:"title"`
	Body  string `json:"body"`
	// WebLink is an in-app path for the staff web app (e.g. "/orders/<id>").
	WebLink *string `json:"web_link,omitempty"`
	// MobileLink is a deep link (scheme tavola://) for the future client mobile app.
	MobileLink *string `json:"mobile_link,omitempty"`
	// Metadata names what the notification is about, e.g. order_id or call_id.
	Metadata  map[string]any `json:"metadata,omitempty"`
	ReadAt    *time.Time     `json:"read_at,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}
