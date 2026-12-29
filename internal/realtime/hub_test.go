package realtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// serve starts a server that registers every connection under userID.
func serve(t *testing.T, h *Hub, userID uuid.UUID, auth Auth) string {
	t.Helper()
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		h.Register(userID, ws, auth)
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func dial(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func waitCount(t *testing.T, h *Hub, id uuid.UUID, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if h.ConnectionCount(id) == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("connections = %d, want %d", h.ConnectionCount(id), want)
}

func TestBroadcastReachesOnlyTheTargetUser(t *testing.T) {
	h := NewHub()
	alice, bob := uuid.New(), uuid.New()
	a := dial(t, serve(t, h, alice, Auth{}))
	b := dial(t, serve(t, h, bob, Auth{}))
	waitCount(t, h, alice, 1)
	waitCount(t, h, bob, 1)

	h.Broadcast(alice, []byte("hello"))

	_ = a.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, msg, err := a.ReadMessage(); err != nil || string(msg) != "hello" {
		t.Fatalf("alice got %q, %v", msg, err)
	}
	_ = b.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	if _, msg, err := b.ReadMessage(); err == nil {
		t.Fatalf("bob received another user's frame: %q", msg)
	}
}

func TestBroadcastVenueIsTenantAndPermissionSafe(t *testing.T) {
	h := NewHub()
	venue, other := uuid.New(), uuid.New()
	cases := map[string]struct {
		auth Auth
		want bool
	}{
		"same venue with permission":    {Auth{VenueID: venue, Perms: []string{"orders.view"}}, true},
		"same venue without permission": {Auth{VenueID: venue, Perms: []string{"menu.view"}}, false},
		"other venue with permission":   {Auth{VenueID: other, Perms: []string{"orders.view"}}, false},
		"no venue":                      {Auth{Perms: []string{"orders.view"}}, false},
	}
	conns := map[string]*websocket.Conn{}
	for name, tc := range cases {
		id := uuid.New()
		conns[name] = dial(t, serve(t, h, id, tc.auth))
		waitCount(t, h, id, 1)
	}
	h.BroadcastVenue(venue, "orders.view", []byte("changed"))
	h.BroadcastVenue(uuid.Nil, "orders.view", []byte("nobody"))

	for name, tc := range cases {
		wait := 150 * time.Millisecond
		if tc.want {
			wait = 5 * time.Second
		}
		_ = conns[name].SetReadDeadline(time.Now().Add(wait))
		_, msg, err := conns[name].ReadMessage()
		if got := err == nil; got != tc.want {
			t.Errorf("%s: received = %v (%q), want %v", name, got, msg, tc.want)
		}
	}
}

func TestDisconnectUnregisters(t *testing.T) {
	h := NewHub()
	id := uuid.New()
	c := dial(t, serve(t, h, id, Auth{}))
	waitCount(t, h, id, 1)
	_ = c.Close()
	waitCount(t, h, id, 0)
}

func TestExpiredTokenClosesConnection(t *testing.T) {
	h := NewHub()
	id := uuid.New()
	c := dial(t, serve(t, h, id, Auth{
		ExpiresAt: time.Now().Add(100 * time.Millisecond),
		Alive:     func(context.Context) bool { return true },
	}))
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _, err := c.ReadMessage()
	var ce *websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != CloseUnauthorized {
		t.Fatalf("err = %v, want close code %d", err, CloseUnauthorized)
	}
	waitCount(t, h, id, 0)
}

// Broadcasting while connections come and go must never send on a closed
// channel. A regression here panics the whole API process.
func TestBroadcastDuringDisconnects(t *testing.T) {
	h := NewHub()
	id := uuid.New()
	url := serve(t, h, id, Auth{})

	stop := make(chan struct{})
	var producers sync.WaitGroup
	for range 4 {
		producers.Add(1)
		go func() {
			defer producers.Done()
			for {
				select {
				case <-stop:
					return
				default:
					h.Broadcast(id, []byte("x"))
				}
			}
		}()
	}

	var clients sync.WaitGroup
	for range 8 {
		clients.Add(1)
		go func() {
			defer clients.Done()
			for range 20 {
				c, _, err := websocket.DefaultDialer.Dial(url, nil)
				if err != nil {
					continue
				}
				_ = c.Close()
			}
		}()
	}
	clients.Wait()
	close(stop)
	producers.Wait()
	waitCount(t, h, id, 0)
}
