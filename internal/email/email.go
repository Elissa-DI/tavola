// Package email provides an email Sender abstraction with an SMTP sender for
// real delivery and a log sender for development.
package email

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"net/smtp"
	"path/filepath"

	"github.com/rs/zerolog/log"
)

// Attachment is a file delivered with an email (e.g. a PDF receipt).
type Attachment struct {
	Filename    string
	ContentType string // e.g. "application/pdf"; defaults by extension if empty
	Content     []byte
}

// Sender delivers an email. Implementations must be safe for concurrent use.
type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
	// SendWithAttachments delivers an HTML email with zero or more file
	// attachments. With no attachments it is equivalent to Send.
	SendWithAttachments(ctx context.Context, to, subject, htmlBody string, attachments []Attachment) error
}

// LogSender logs emails instead of sending them. Use in development.
type LogSender struct{}

// NewLogSender constructs a LogSender.
func NewLogSender() *LogSender { return &LogSender{} }

var _ Sender = (*LogSender)(nil)

// Send logs the email. The body is included because this sender is only used in
// development (SMTP disabled); it lets developers see verification/reset links
// without a mail server. Never enable the log sender in production.
func (s *LogSender) Send(_ context.Context, to, subject, body string) error {
	log.Info().Str("to", to).Str("subject", subject).Str("body", body).Msg("[email:log] would send email")
	return nil
}

// SendWithAttachments logs the email and the names/sizes of its attachments.
func (s *LogSender) SendWithAttachments(_ context.Context, to, subject, _ string, attachments []Attachment) error {
	ev := log.Info().Str("to", to).Str("subject", subject)
	for i, a := range attachments {
		ev = ev.Str(fmt.Sprintf("attachment_%d", i), fmt.Sprintf("%s (%d bytes)", a.Filename, len(a.Content)))
	}
	ev.Msg("[email:log] would send email with attachments")
	return nil
}

// SMTPSender sends email over SMTP.
type SMTPSender struct {
	host string
	port string
	user string
	pass string
	from string
}

// NewSMTPSender constructs an SMTPSender.
func NewSMTPSender(host, port, user, pass, from string) *SMTPSender {
	return &SMTPSender{host: host, port: port, user: user, pass: pass, from: from}
}

var _ Sender = (*SMTPSender)(nil)

// Send delivers the email over SMTP with PLAIN auth.
func (s *SMTPSender) Send(_ context.Context, to, subject, body string) error {
	addr := s.host + ":" + s.port
	auth := smtp.PlainAuth("", s.user, s.pass, s.host)
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n%s",
		s.from, to, subject, body)
	return smtp.SendMail(addr, auth, s.from, []string{to}, []byte(msg))
}

// SendWithAttachments delivers an HTML email with file attachments as a
// multipart/mixed MIME message. With no attachments it falls back to Send.
func (s *SMTPSender) SendWithAttachments(ctx context.Context, to, subject, htmlBody string, attachments []Attachment) error {
	if len(attachments) == 0 {
		return s.Send(ctx, to, subject, htmlBody)
	}
	addr := s.host + ":" + s.port
	auth := smtp.PlainAuth("", s.user, s.pass, s.host)

	boundary := "tavola_part_boundary_8f3a2b1c"
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\n", s.from)
	fmt.Fprintf(&b, "To: %s\r\n", to)
	fmt.Fprintf(&b, "Subject: %s\r\n", subject)
	b.WriteString("MIME-Version: 1.0\r\n")
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n", boundary)

	// HTML body part.
	fmt.Fprintf(&b, "--%s\r\n", boundary)
	b.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	writeBase64(&b, []byte(htmlBody))

	// Attachment parts.
	for _, a := range attachments {
		ct := a.ContentType
		if ct == "" {
			ct = mime.TypeByExtension(filepath.Ext(a.Filename))
			if ct == "" {
				ct = "application/octet-stream"
			}
		}
		fmt.Fprintf(&b, "--%s\r\n", boundary)
		fmt.Fprintf(&b, "Content-Type: %s\r\n", ct)
		b.WriteString("Content-Transfer-Encoding: base64\r\n")
		fmt.Fprintf(&b, "Content-Disposition: attachment; filename=%q\r\n\r\n", a.Filename)
		writeBase64(&b, a.Content)
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)

	return smtp.SendMail(addr, auth, s.from, []string{to}, b.Bytes())
}

// writeBase64 writes data as base64 in 76-character lines (RFC 2045).
func writeBase64(b *bytes.Buffer, data []byte) {
	enc := base64.StdEncoding.EncodeToString(data)
	for len(enc) > 76 {
		b.WriteString(enc[:76])
		b.WriteString("\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc)
	b.WriteString("\r\n")
}
