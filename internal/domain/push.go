package domain

import (
	"regexp"

	"github.com/google/uuid"
)

// PushDevice is a phone that receives push notifications.
type PushDevice struct {
	Token    string
	Platform string // ios | android
}

// StaffPushDevice is a phone a staff member is signed in on.
type StaffPushDevice struct {
	PushDevice
	UserID    uuid.UUID
	VenueID   uuid.UUID
	SessionID uuid.UUID
}

// MaxGuestDevices is how many phones can follow one order.
const MaxGuestDevices = 3

// PushMessage is one notification for one phone.
type PushMessage struct {
	Token   string
	Title   string
	Body    string
	Channel string
	Data    map[string]string
}

var pushTokenRe = regexp.MustCompile(`^Expo(nent)?PushToken\[[A-Za-z0-9_-]{10,64}\]$`)

// ValidPushToken reports whether s looks like a token of the Expo push service.
func ValidPushToken(s string) bool { return pushTokenRe.MatchString(s) }

// PushChannelOrder is the channel of news about a guest's own order.
const PushChannelOrder = "order"

// pushChannels maps a notification kind to the channel that gives it its sound
// in the mobile app. An empty channel means no push.
var pushChannels = map[string]string{
	"ticket_assigned":     "deliver",
	"waiter_call":         "call",
	"ticket_new":          "kitchen",
	"ticket_new_bar":      "bar",
	"ticket_cancelled":    "cancelled",
	"ticket_unstaffed":    "attention",
	"ticket_waiting":      "attention",
	"waiter_call_waiting": "attention",
	"payment_due":         "attention",
	"ticket_preparing":    "",
}

// PushChannel returns the channel for a notification kind, and false when the
// kind is not worth a push.
func PushChannel(kind string) (string, bool) {
	channel, known := pushChannels[kind]
	if !known {
		return "update", true
	}
	return channel, channel != ""
}
