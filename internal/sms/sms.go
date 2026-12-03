// Package sms provides an SMS Sender abstraction. A log sender ships now; a
// real provider (e.g. Twilio) implements the same interface later.
package sms

import (
	"context"

	"github.com/rs/zerolog/log"
)

// Sender delivers an SMS to a phone number.
type Sender interface {
	Send(ctx context.Context, to, body string) error
}

// LogSender logs SMS messages instead of sending them.
type LogSender struct{}

// NewLogSender constructs a LogSender.
func NewLogSender() *LogSender { return &LogSender{} }

// Send logs the SMS.
func (s *LogSender) Send(_ context.Context, to, body string) error {
	log.Info().Str("to", to).Int("len", len(body)).Msg("[sms:log] would send sms")
	return nil
}
