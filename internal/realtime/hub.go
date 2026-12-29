// Package realtime provides an in-process WebSocket hub that pushes live events
// (in-app notifications, and "something changed" frames for a venue) to connected users. It is intentionally
// dependency-light: callers Register a connection under a user id and Broadcast
// a JSON frame to every connection that user has open. The hub is safe for
// concurrent use and fails soft — a dead or slow connection is dropped, never
// blocking the producer.
package realtime

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"
)

const (
	// writeWait is the time allowed to write a single frame to a peer.
	writeWait = 10 * time.Second
	// pingPeriod is how often a keepalive ping is sent. Must be < pongWait.
	pingPeriod = 30 * time.Second
	// pongWait is how long we wait for a pong before considering the peer dead.
	pongWait = 60 * time.Second
	// sendBuffer bounds a connection's outbound queue; a peer that falls this
	// far behind is dropped rather than growing memory without bound.
	sendBuffer = 32
	// aliveTimeout bounds the periodic authorization re-check.
	aliveTimeout = 5 * time.Second

	// CloseUnauthorized tells the client its credentials no longer hold, so it
	// must refresh its token (or sign in) before reconnecting.
	CloseUnauthorized = 4401
)

// Auth bounds how long a connection may outlive the credentials that opened it.
// A handshake is authorized once, but the socket can stay open for hours.
type Auth struct {
	// ExpiresAt closes the connection when the access token expires. Zero means
	// no deadline.
	ExpiresAt time.Time
	// Alive is re-checked on every ping; returning false closes the connection
	// (e.g. the session was revoked). Nil disables the check.
	Alive func(ctx context.Context) bool

	// VenueID and Perms come from the same token and decide which venue-wide
	// frames the connection may receive. Zero values receive none.
	VenueID uuid.UUID
	Perms   []string
}

// Conn is one live WebSocket connection owned by the hub. The hub serializes
// all writes through the send channel so a single goroutine owns the socket.
type Conn struct {
	userID uuid.UUID
	ws     *websocket.Conn
	send   chan []byte
	hub    *Hub
	auth   Auth
}

// Hub tracks live connections keyed by user id and fans out frames to them.
type Hub struct {
	mu    sync.RWMutex
	conns map[uuid.UUID]map[*Conn]struct{}
}

// NewHub constructs an empty Hub.
func NewHub() *Hub {
	return &Hub{conns: make(map[uuid.UUID]map[*Conn]struct{})}
}

// Register adopts an upgraded WebSocket connection for the given user and starts
// its read and write pumps. It returns immediately; the pumps run until the
// connection closes, at which point it is unregistered automatically.
func (h *Hub) Register(userID uuid.UUID, ws *websocket.Conn, auth Auth) {
	c := &Conn{
		userID: userID,
		ws:     ws,
		send:   make(chan []byte, sendBuffer),
		hub:    h,
		auth:   auth,
	}

	h.mu.Lock()
	set := h.conns[userID]
	if set == nil {
		set = make(map[*Conn]struct{})
		h.conns[userID] = set
	}
	set[c] = struct{}{}
	h.mu.Unlock()

	go c.writePump()
	go c.readPump()
}

// unregister removes a connection and closes its send channel. The channel is
// closed under the write lock and only by the caller that removed the entry, so
// it closes exactly once and never while Broadcast (which sends under the read
// lock) is mid-send.
func (h *Hub) unregister(c *Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	set, ok := h.conns[c.userID]
	if !ok {
		return
	}
	if _, ok := set[c]; !ok {
		return
	}
	delete(set, c)
	if len(set) == 0 {
		delete(h.conns, c.userID)
	}
	close(c.send)
}

// Broadcast delivers payload to every live connection the user holds. It never
// blocks: a connection whose buffer is full is dropped. Safe to call with a
// user who has no connections (no-op) and on a nil hub (no-op), so producers can
// stay oblivious to whether the realtime feature is wired.
func (h *Hub) Broadcast(userID uuid.UUID, payload []byte) {
	if h == nil {
		return
	}
	// Sends are non-blocking, so holding the read lock across them is cheap and
	// guarantees no connection in the set has a closed channel.
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.conns[userID] {
		c.enqueue(payload)
	}
}

// BroadcastVenue delivers payload to every connection of a venue whose token
// carries the permission. Like Broadcast it never blocks and is a no-op on a nil
// hub.
func (h *Hub) BroadcastVenue(venueID uuid.UUID, permission string, payload []byte) {
	if h == nil || venueID == uuid.Nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, set := range h.conns {
		for c := range set {
			if c.auth.VenueID == venueID && slices.Contains(c.auth.Perms, permission) {
				c.enqueue(payload)
			}
		}
	}
}

// enqueue queues a frame without blocking. The caller holds the hub's read lock.
func (c *Conn) enqueue(payload []byte) {
	select {
	case c.send <- payload:
	default:
		// Slow consumer: closing the socket ends its read pump, which
		// unregisters it. The producer is never blocked.
		log.Warn().Str("user", c.userID.String()).Msg("realtime: dropping slow websocket connection")
		_ = c.ws.Close()
	}
}

// ConnectionCount reports the number of live connections for a user (test aid).
func (h *Hub) ConnectionCount(userID uuid.UUID) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.conns[userID])
}

// readPump drains inbound frames (only to process control frames / detect
// close) and keeps the read deadline fresh via pong handlers.
func (c *Conn) readPump() {
	defer func() {
		c.hub.unregister(c)
		_ = c.ws.Close()
	}()
	c.ws.SetReadLimit(1024)
	_ = c.ws.SetReadDeadline(time.Now().Add(pongWait))
	c.ws.SetPongHandler(func(string) error {
		return c.ws.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		if _, _, err := c.ws.ReadMessage(); err != nil {
			return
		}
	}
}

// writePump owns the socket's writes: it flushes queued frames, sends periodic
// pings, and ends the connection on a write error or once its authorization
// lapses.
func (c *Conn) writePump() {
	ticker := time.NewTicker(pingPeriod)
	var expired <-chan time.Time // nil (blocks forever) when there is no deadline
	if !c.auth.ExpiresAt.IsZero() {
		timer := time.NewTimer(time.Until(c.auth.ExpiresAt))
		defer timer.Stop()
		expired = timer.C
	}
	defer func() {
		ticker.Stop()
		_ = c.ws.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				c.writeClose(websocket.CloseNormalClosure, "")
				return
			}
			_ = c.ws.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.ws.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-expired:
			c.writeClose(CloseUnauthorized, "token expired")
			return
		case <-ticker.C:
			if !c.stillAuthorized() {
				c.writeClose(CloseUnauthorized, "session revoked")
				return
			}
			_ = c.ws.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.ws.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (c *Conn) stillAuthorized() bool {
	if c.auth.Alive == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), aliveTimeout)
	defer cancel()
	return c.auth.Alive(ctx)
}

func (c *Conn) writeClose(code int, reason string) {
	_ = c.ws.SetWriteDeadline(time.Now().Add(writeWait))
	_ = c.ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason))
}
