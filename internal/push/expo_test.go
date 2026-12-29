package push

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Elissa-DI/tavola/internal/domain"
)

func messages(n int) []domain.PushMessage {
	out := make([]domain.PushMessage, n)
	for i := range out {
		out[i] = domain.PushMessage{Token: fmt.Sprintf("ExponentPushToken[%022d]", i), Title: "Deliver to Table 4",
			Body: "Collect from Bar", Channel: "deliver", Data: map[string]string{"kind": "ticket_assigned"}}
	}
	return out
}

func server(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL+"/send", "secret-access")
	c.wait = time.Millisecond
	return c
}

func batch(t *testing.T, r *http.Request) []map[string]any {
	t.Helper()
	var got []map[string]any
	if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
		t.Error(err)
	}
	return got
}

// accept answers every message with a ticket named after its token.
func accept(w http.ResponseWriter, got []map[string]any) {
	tickets := make([]map[string]any, 0, len(got))
	for _, m := range got {
		tickets = append(tickets, map[string]any{"status": "ok", "id": "r-" + m["to"].(string)})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": tickets})
}

func TestSendInBatches(t *testing.T) {
	var sizes []int
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		got := batch(t, r)
		sizes = append(sizes, len(got))
		if r.Header.Get("Authorization") != "Bearer secret-access" {
			t.Error("the access token is missing")
		}
		if m := got[0]; m["channelId"] != "deliver" || m["sound"] != "deliver.wav" || m["priority"] != "high" {
			t.Errorf("unexpected message: %v", m)
		}
		accept(w, got)
	})
	msgs := messages(250)
	results := c.Send(context.Background(), msgs)
	if fmt.Sprint(sizes) != "[100 100 50]" {
		t.Errorf("batches = %v", sizes)
	}
	for i, r := range results {
		if r.Receipt != "r-"+msgs[i].Token || r.Error != "" {
			t.Fatalf("result %d does not belong to its message: %+v", i, r)
		}
	}
}

func TestSendTriesAgainOnlyWhenItHelps(t *testing.T) {
	for _, tc := range []struct {
		status, calls int
		wantErr       bool
	}{
		{http.StatusTooManyRequests, 3, false}, // the third attempt works
		{http.StatusServiceUnavailable, 3, false},
		{http.StatusUnauthorized, 1, true},
	} {
		var calls atomic.Int32
		c := server(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) < 3 {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, `{"errors":[{"code":"BUSY","message":"ExponentPushToken[leak]"}]}`)
				return
			}
			accept(w, batch(t, r))
		})
		r := c.Send(context.Background(), messages(1))[0]
		if int(calls.Load()) != tc.calls || (r.Error != "") != tc.wantErr {
			t.Errorf("status %d: %d calls, result %+v", tc.status, calls.Load(), r)
		}
		if strings.Contains(r.Error, "leak") {
			t.Error("the error repeats a token")
		}
	}
}

func TestSendGivesUp(t *testing.T) {
	var calls atomic.Int32
	c := server(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	})
	if r := c.Send(context.Background(), messages(2)); r[0].Error == "" || r[1].Error == "" {
		t.Error("a failed request must fail every message")
	}
	if calls.Load() != maxAttempts {
		t.Errorf("%d attempts, want %d", calls.Load(), maxAttempts)
	}
}

func TestSendDeadPhone(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"status":"ok","id":"a"},
			{"status":"error","message":"no","details":{"error":"DeviceNotRegistered"}}]}`)
	})
	r := c.Send(context.Background(), messages(2))
	if r[0].Dead() || !r[1].Dead() {
		t.Errorf("results = %+v", r)
	}
}

// A guest can register a token of another app. It must not silence the others.
func TestSendIsolatesAForeignToken(t *testing.T) {
	msgs := messages(8)
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		got := batch(t, r)
		for _, m := range got {
			if m["to"] == msgs[5].Token && len(got) > 1 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"errors":[{"code":"PUSH_TOO_MANY_EXPERIENCE_IDS"}]}`)
				return
			}
		}
		accept(w, got)
	})
	for i, r := range c.Send(context.Background(), msgs) {
		if r.Receipt != "r-"+msgs[i].Token {
			t.Errorf("message %d was lost: %+v", i, r)
		}
	}
}

func TestReceipts(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/getReceipts" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":{"a":{"status":"ok"},"b":{"status":"error","details":{"error":"DeviceNotRegistered"}}}}`)
	})
	got, err := c.Receipts(context.Background(), []string{"a", "b", "c"})
	if err != nil || len(got) != 2 || got["a"].Error != "" || !got["b"].Dead() {
		t.Errorf("receipts = %v, %v", got, err)
	}
}

func TestClip(t *testing.T) {
	if got := clip(strings.Repeat("é", 300), maxBodyRunes); len([]rune(got)) != maxBodyRunes {
		t.Errorf("clipped to %d", len([]rune(got)))
	}
}
