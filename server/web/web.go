// Package web serves the browser files and the game WebSocket on one port.
// The WebSocket lives at "/" because public/client.js connects to
// ws://<page host>:<page port>/.
package web

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"bankshot/server/delivery"
	"bankshot/server/room"
)

const writeTimeout = 5 * time.Second

type handler struct {
	ctx    context.Context // ends every connection on shutdown
	hub    *room.Hub
	static http.Handler
	clock  func() time.Duration
	logf   func(string, ...any)
	onSent func(addr string, s delivery.Sent)
}

// NewHandler serves files from static and upgrades WebSocket requests. clock
// is the server's monotonic clock, used for confirmation arrival times and
// delivery timestamps. onSent, if not nil, is told about every message
// written to a browser (the -debug delivery log).
func NewHandler(ctx context.Context, hub *room.Hub, static fs.FS, clock func() time.Duration,
	logf func(string, ...any), onSent func(addr string, s delivery.Sent)) http.Handler {
	if onSent == nil {
		onSent = func(string, delivery.Sent) {}
	}
	return &handler{ctx: ctx, hub: hub, static: http.FileServerFS(static), clock: clock, logf: logf, onSent: onSent}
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
	c := &client{conn: conn, addr: r.RemoteAddr, logf: h.logf, done: make(chan struct{})}
	c.q = delivery.NewQueue(h.clock, c.write, func(s delivery.Sent) { h.onSent(c.addr, s) })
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
	c.q.DropPending() // the browser is gone; nothing queued can reach it
	h.hub.Leave(c)
	c.Close()
	<-c.done
	h.logf("connection from %s closed", c.addr)
}

// client is one browser. Its messages go through a delivery.Queue, which
// holds each one for the time the room asked and writes them in order on the
// writeLoop goroutine, so Send never blocks the room.
type client struct {
	conn *websocket.Conn
	addr string
	logf func(string, ...any)
	q    *delivery.Queue
	done chan struct{}
}

func (c *client) Send(b []byte, hold time.Duration) {
	if !c.q.Push(b, hold) {
		// Full (the browser stopped reading), closed or broken. Skipping a
		// gameplay message would break ordering, so end the connection.
		c.logf("%s: message not queued; closing the connection", c.addr)
		c.conn.CloseNow()
	}
}

func (c *client) DropPending() {
	if n := c.q.DropPending(); n > 0 {
		c.logf("%s: dropped %d queued messages", c.addr, n)
	}
}

func (c *client) Close() { c.q.Close() }

func (c *client) write(b []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	return c.conn.Write(ctx, websocket.MessageText, b)
}

// writeLoop delivers queued messages until Close, then closes the connection
// normally; on a write error it drops the connection.
func (c *client) writeLoop() {
	defer close(c.done)
	if err := c.q.Run(); errors.Is(err, delivery.ErrClosed) {
		c.conn.Close(websocket.StatusNormalClosure, "")
		return
	}
	c.conn.CloseNow()
}
