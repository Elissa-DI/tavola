// Package push talks to the Expo push service, which forwards notifications to
// Apple and Google. It knows nothing about who a phone belongs to.
// See https://docs.expo.dev/push-notifications/sending-notifications/.
package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Elissa-DI/tavola/internal/domain"
)

const (
	maxBatch      = 100  // notifications in one request
	maxReceipts   = 1000 // receipts in one request
	maxAttempts   = 4
	maxWait       = 30 * time.Second
	maxAnswer     = 4 << 20
	messageTTL    = 3600 // seconds; an hour later the news is old
	maxTitleRunes = 100
	maxBodyRunes  = 240 // the whole payload must stay under 4 KiB

	// codeDead means the app was removed from the phone or push was refused.
	codeDead = "DeviceNotRegistered"
)

// Result is what became of one message.
type Result struct {
	// Receipt is the id to ask about later; empty when the message was refused.
	Receipt string
	// Error is a short code without any token, or empty.
	Error string
}

// Dead reports whether the phone can no longer be reached.
func (r Result) Dead() bool { return r.Error == codeDead }

// Client sends notifications through the Expo push service.
type Client struct {
	sendURL     string
	receiptsURL string
	accessToken string
	http        *http.Client
	wait        time.Duration // before the first retry
}

// NewClient constructs a Client. accessToken may be empty.
func NewClient(sendURL, accessToken string) *Client {
	return &Client{
		sendURL:     sendURL,
		receiptsURL: strings.TrimSuffix(sendURL, "/send") + "/getReceipts",
		accessToken: accessToken,
		http:        &http.Client{Timeout: 10 * time.Second},
		wait:        time.Second,
	}
}

type message struct {
	To        string            `json:"to"`
	Title     string            `json:"title"`
	Body      string            `json:"body"`
	Data      map[string]string `json:"data"`
	Priority  string            `json:"priority"`
	TTL       int               `json:"ttl"`
	ChannelID string            `json:"channelId"` // Android: the channel has the sound
	Sound     string            `json:"sound"`     // iOS: a file inside the app
}

type outcome struct {
	Status  string `json:"status"`
	ID      string `json:"id"`
	Details struct {
		Error string `json:"error"`
	} `json:"details"`
}

func (o outcome) code() string {
	switch {
	case o.Status == "ok":
		return ""
	case o.Details.Error == "":
		return "unknown"
	default:
		return o.Details.Error
	}
}

// Send delivers the messages in batches and returns one result per message, in
// the same order.
func (c *Client) Send(ctx context.Context, msgs []domain.PushMessage) []Result {
	out := make([]Result, 0, len(msgs))
	for start := 0; start < len(msgs); start += maxBatch {
		out = append(out, c.sendBatch(ctx, msgs[start:min(start+maxBatch, len(msgs))])...)
	}
	return out
}

func (c *Client) sendBatch(ctx context.Context, msgs []domain.PushMessage) []Result {
	batch := make([]message, 0, len(msgs))
	for _, m := range msgs {
		batch = append(batch, message{
			To: m.Token, Title: clip(m.Title, maxTitleRunes), Body: clip(m.Body, maxBodyRunes), Data: m.Data,
			Priority: "high", TTL: messageTTL, ChannelID: m.Channel, Sound: m.Channel + ".wav",
		})
	}
	var tickets []outcome
	err := c.post(ctx, c.sendURL, batch, &tickets)
	if err == nil && len(tickets) != len(msgs) {
		err = &requestError{code: "bad_answer"}
	}
	if err != nil {
		// One bad message (e.g. a token of another app) makes Expo refuse them all.
		// Halving the batch keeps it from silencing everybody else.
		var refused *requestError
		if errors.As(err, &refused) && refused.status == http.StatusBadRequest && len(msgs) > 1 {
			half := len(msgs) / 2
			return append(c.sendBatch(ctx, msgs[:half]), c.sendBatch(ctx, msgs[half:])...)
		}
		out := make([]Result, len(msgs))
		for i := range out {
			out[i].Error = err.Error()
		}
		return out
	}
	out := make([]Result, len(msgs))
	for i, t := range tickets {
		out[i] = Result{Receipt: t.ID, Error: t.code()}
	}
	return out
}

// Receipts asks what became of accepted messages. Ids without an answer yet are
// missing from the result.
func (c *Client) Receipts(ctx context.Context, ids []string) (map[string]Result, error) {
	out := make(map[string]Result, len(ids))
	for start := 0; start < len(ids); start += maxReceipts {
		var got map[string]outcome
		body := map[string][]string{"ids": ids[start:min(start+maxReceipts, len(ids))]}
		if err := c.post(ctx, c.receiptsURL, body, &got); err != nil {
			return out, err
		}
		for id, r := range got {
			out[id] = Result{Receipt: id, Error: r.code()}
		}
	}
	return out, nil
}

// requestError is a refused request. It holds a code, never the answer's text,
// because that text can quote tokens.
type requestError struct {
	status     int
	code       string
	retryAfter time.Duration
}

func (e *requestError) Error() string {
	if e.status == 0 {
		return e.code
	}
	return fmt.Sprintf("%s (http %d)", e.code, e.status)
}

func (e *requestError) temporary() bool {
	return e.status == http.StatusTooManyRequests || e.status >= 500
}

// post sends body and decodes the answer's "data" into dst. It tries again only
// when Expo says it is busy or broken: after a timeout the message may have been
// accepted, and a second copy is worse than none.
func (c *Client) post(ctx context.Context, url string, body, dst any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	for attempt := 1; ; attempt++ {
		err = c.try(ctx, url, raw, dst)
		var failed *requestError
		if err == nil || !errors.As(err, &failed) || !failed.temporary() || attempt == maxAttempts {
			return err
		}
		wait := time.Duration(float64(c.wait<<(attempt-1)) * (0.75 + rand.Float64()/2))
		select {
		case <-ctx.Done():
			return err
		case <-time.After(min(max(wait, failed.retryAfter), maxWait)):
		}
	}
}

func (c *Client) try(ctx context.Context, url string, raw []byte, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.accessToken)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return &requestError{code: "unreachable"}
	}
	defer func() { _ = res.Body.Close() }()

	var answer struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(&answer)
	if res.StatusCode != http.StatusOK || len(answer.Errors) > 0 {
		failed := &requestError{status: res.StatusCode, code: "refused"}
		if len(answer.Errors) > 0 && answer.Errors[0].Code != "" {
			failed.code = answer.Errors[0].Code
		}
		if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 {
			failed.retryAfter = time.Duration(min(s, 3600)) * time.Second
		}
		return failed
	}
	if decodeErr != nil || json.Unmarshal(answer.Data, dst) != nil {
		return &requestError{code: "bad_answer"}
	}
	return nil
}

func clip(s string, most int) string {
	r := []rune(s)
	if len(r) <= most {
		return s
	}
	return strings.TrimSpace(string(r[:most-1])) + "…"
}
