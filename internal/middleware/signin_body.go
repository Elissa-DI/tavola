package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/mail"
	"strings"

	"github.com/gin-gonic/gin"
)

// maxSignInBody bounds how much of a sign-in body is read ahead of the handler.
const maxSignInBody = 16 << 10

const signInFieldsKey = "sign_in_fields"

// signInFields are the only parts of a sign-in body middleware looks at. The
// password is never decoded.
type signInFields struct {
	VenueSlug string `json:"venue_slug"`
	Email     string `json:"email"`
	MFAToken  string `json:"mfa_token"`
}

// peekSignIn reads who a sign-in request claims to be and leaves the body
// intact for the handler. Only call it on sign-in routes.
func peekSignIn(c *gin.Context) signInFields {
	if v, ok := c.Get(signInFieldsKey); ok {
		return v.(signInFields)
	}
	var f signInFields
	if c.Request.Body != nil {
		body := c.Request.Body
		head, err := io.ReadAll(io.LimitReader(body, maxSignInBody))
		var rest io.Reader = body
		if err != nil {
			rest = failingReader{err} // the handler must see the same read error
		}
		c.Request.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(head), rest), body}
		if json.Unmarshal(head, &f) != nil {
			f = signInFields{}
		}
	}
	// People type passwords into the email field; keep only real addresses.
	f.Email = strings.TrimSpace(f.Email)
	if a, err := mail.ParseAddress(f.Email); err != nil || a.Address != f.Email || len(f.Email) > 254 {
		f.Email = ""
	}
	f.VenueSlug = strings.ToLower(strings.TrimSpace(f.VenueSlug))
	c.Set(signInFieldsKey, f)
	return f
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }
