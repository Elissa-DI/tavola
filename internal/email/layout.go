package email

import (
	"fmt"
	"html"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// Brand holds the reusable, configurable pieces of every email: the header
// identity and the footer contact block. These are "props" — set once from
// config and shared by every message, overridable per build if ever needed.
type Brand struct {
	Name         string // shown in the header and footer
	TagLine      string // optional small line under the header name
	SupportEmail string
	Location     string // e.g. "Kigali, Rwanda"
	Website      string // e.g. "https://tavola.app"
	AccentColor  string // hex, e.g. "#0f2a43"; defaults applied if empty
}

// Builder renders transactional emails into a single, consistent, formal HTML
// layout (header + body + footer) so callers never hand-write a full document.
// Callers compose the body from the small helpers (Heading, Paragraph, Button,
// Muted) and pass the result to Render. CSS is inlined and the layout is
// table-based for broad email-client compatibility.
type Builder struct{ current atomic.Pointer[Brand] }

// NewBuilder constructs a Builder, applying sensible defaults.
func NewBuilder(b Brand) *Builder {
	builder := &Builder{}
	builder.store(b)
	return builder
}

// SetBrand replaces the brand used by every later message. It is safe to call
// while messages are being built. A website that is not an http(s) address is
// dropped, because it becomes a link.
func (b *Builder) SetBrand(brand Brand) {
	if u, err := url.Parse(brand.Website); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		brand.Website = ""
	}
	b.store(brand)
}

// Brand returns the brand in use.
func (b *Builder) Brand() Brand { return *b.current.Load() }

func (b *Builder) store(brand Brand) {
	if brand.Name == "" {
		brand.Name = "App"
	}
	if brand.AccentColor == "" {
		brand.AccentColor = "#0f2a43"
	}
	b.current.Store(&brand)
}

// Heading returns a styled section heading for use inside a body.
func (b *Builder) Heading(text string) string {
	return fmt.Sprintf(
		`<h1 style="margin:0 0 16px;font-size:22px;line-height:1.3;color:#111827;font-weight:700;">%s</h1>`,
		html.EscapeString(text))
}

// Paragraph returns a styled paragraph. The text is escaped; pass plain words.
func (b *Builder) Paragraph(text string) string {
	return fmt.Sprintf(
		`<p style="margin:0 0 16px;font-size:15px;line-height:1.6;color:#374151;">%s</p>`,
		html.EscapeString(text))
}

// Muted returns small, secondary text (e.g. an expiry note).
func (b *Builder) Muted(text string) string {
	return fmt.Sprintf(
		`<p style="margin:0 0 8px;font-size:13px;line-height:1.5;color:#6b7280;">%s</p>`,
		html.EscapeString(text))
}

// Button returns a "bulletproof" (table-based) call-to-action button. Links in
// the body should be rendered as buttons via this helper rather than inline
// anchors, so the primary action is obvious.
func (b *Builder) Button(label, url string) string {
	accent := b.Brand().AccentColor
	return fmt.Sprintf(`
<table role="presentation" cellspacing="0" cellpadding="0" style="margin:8px 0 20px;">
  <tr>
    <td align="center" bgcolor="%s" style="border-radius:8px;">
      <a href="%s" target="_blank"
         style="display:inline-block;padding:13px 26px;font-size:15px;font-weight:600;
                color:#ffffff;text-decoration:none;border-radius:8px;background:%s;">%s</a>
    </td>
  </tr>
</table>`, accent, html.EscapeString(url), accent, html.EscapeString(label))
}

// Render wraps composed body HTML in the full branded layout and returns a
// complete HTML document ready to send as the email body.
func (b *Builder) Render(innerHTML string) string {
	brand := b.Brand()
	accent := brand.AccentColor
	year := time.Now().Year()

	var footer strings.Builder
	footer.WriteString(`<p style="margin:0 0 6px;font-size:13px;color:#9ca3af;">`)
	footer.WriteString(html.EscapeString(brand.Name))
	if brand.Location != "" {
		footer.WriteString(" &middot; " + html.EscapeString(brand.Location))
	}
	footer.WriteString(`</p>`)
	var contacts []string
	if brand.SupportEmail != "" {
		contacts = append(contacts, fmt.Sprintf(
			`<a href="mailto:%s" style="color:#6b7280;text-decoration:underline;">%s</a>`,
			html.EscapeString(brand.SupportEmail), html.EscapeString(brand.SupportEmail)))
	}
	if brand.Website != "" {
		contacts = append(contacts, fmt.Sprintf(
			`<a href="%s" style="color:#6b7280;text-decoration:underline;">%s</a>`,
			html.EscapeString(brand.Website), html.EscapeString(brand.Website)))
	}
	if len(contacts) > 0 {
		footer.WriteString(`<p style="margin:0 0 6px;font-size:13px;color:#9ca3af;">` +
			strings.Join(contacts, " &nbsp;|&nbsp; ") + `</p>`)
	}
	footer.WriteString(fmt.Sprintf(
		`<p style="margin:0;font-size:12px;color:#b5bcc6;">&copy; %d %s. All rights reserved.</p>`,
		year, html.EscapeString(brand.Name)))

	tag := ""
	if brand.TagLine != "" {
		tag = fmt.Sprintf(
			`<div style="font-size:12px;color:#c7d2da;margin-top:2px;">%s</div>`,
			html.EscapeString(brand.TagLine))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light only"></head>
<body style="margin:0;padding:0;background:#f4f5f7;">
<table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="background:#f4f5f7;">
<tr><td align="center" style="padding:28px 12px;">
  <table role="presentation" width="100%%" cellspacing="0" cellpadding="0"
         style="max-width:560px;background:#ffffff;border-radius:12px;overflow:hidden;
                box-shadow:0 1px 3px rgba(16,24,40,0.08);font-family:-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;">
    <tr><td style="background:%s;padding:22px 28px;">
      <div style="font-size:19px;font-weight:700;color:#ffffff;letter-spacing:0.2px;">%s</div>%s
    </td></tr>
    <tr><td style="padding:30px 28px 8px;">%s</td></tr>
    <tr><td style="padding:18px 28px 26px;border-top:1px solid #eef0f3;">%s</td></tr>
  </table>
</td></tr>
</table>
</body></html>`,
		accent, html.EscapeString(brand.Name), tag, innerHTML, footer.String())
}
