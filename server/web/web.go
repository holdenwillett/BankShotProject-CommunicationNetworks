// Package web serves the browser files and the game WebSocket on one port.
// The WebSocket lives at "/" because public/client.js connects to
// ws://<page host>:<page port>/.
package web

import (
	"context"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"bankshot/server/room"
)

const (
	outboxSize   = 256 // messages queued per client before it counts as stuck
	writeTimeout = 5 * time.Second
)

type handler struct {
	ctx    context.Context // ends every connection on shutdown
	hub    *room.Hub
	static http.Handler
	clock  func() time.Duration
	logf   func(string, ...any)
}

// NewHandler serves files from static and upgrades WebSocket requests. clock
// is the server's monotonic clock used for confirmation arrival times.
func NewHandler(ctx context.Context, hub *room.Hub, static fs.FS, clock func() time.Duration,
	logf func(string, ...any)) http.Handler {
	return &handler{ctx: ctx, hub: hub, static: http.FileServerFS(static), clock: clock, logf: logf}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		h.serveWS(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store") // always load the current client build
	h.static.ServeHTTP(w, r)
}

func (h *handler) serveWS(w http.ResponseWriter, r *http.Request) {
	// Default options check that the page's Origin matches the host it was
	// served from, so another site cannot drive a seat.
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		h.logf("websocket accept from %s: %v", r.RemoteAddr, err)
		return
	}
	c := &client{conn: conn, out: make(chan []byte, outboxSize), done: make(chan struct{}), logf: h.logf,
		addr: r.RemoteAddr}
	go c.writeLoop()
	h.logf("connection from %s", c.addr)

	h.hub.Join(c)
	for {
		_, data, err := conn.Read(h.ctx)
		// Arrival time for the timing log: sampled as soon as the frame is
		// read, before any parsing or queueing.
		at := h.clock()
		if err != nil {
			break
		}
		h.hub.Handle(c, data, at)
	}
	h.hub.Leave(c)
	c.Close()
	<-c.done
	h.logf("connection from %s closed", c.addr)
}

// client is one browser. Send never blocks the room: messages go to a
// buffered outbox drained by writeLoop, in order.
type client struct {
	conn *websocket.Conn
	addr string
	logf func(string, ...any)

	mu     sync.Mutex
	out    chan []byte
	closed bool
	done   chan struct{}
}

func (c *client) Send(b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	select {
	case c.out <- b:
	default:
		// The browser stopped reading. Dropping a gameplay message would break
		// ordering, so end the connection instead.
		c.logf("%s outbox full; closing", c.addr)
		c.closed = true
		close(c.out)
	}
}

func (c *client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.out)
	}
}

// writeLoop writes queued messages, then closes the connection normally once
// Close was called and the outbox is empty.
func (c *client) writeLoop() {
	defer close(c.done)
	for b := range c.out {
		ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
		err := c.conn.Write(ctx, websocket.MessageText, b)
		cancel()
		if err != nil {
			c.conn.CloseNow()
			for range c.out { // discard the rest until Close
			}
			return
		}
	}
	c.conn.Close(websocket.StatusNormalClosure, "")
}
