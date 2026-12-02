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

const (
	writeTimeout = 5 * time.Second
	// A browser that has not answered a ping within pingTimeout is dropped,
	// so a sleeping laptop or lost Wi-Fi frees its seat within ~10 s instead
	// of waiting minutes for TCP to notice. Ping frames are a few bytes.
	pingEvery   = 5 * time.Second
	pingTimeout = 5 * time.Second
)

type handler struct {
	ctx    context.Context // ends every connection on shutdown
	hub    *room.Hub
	static http.Handler
	clock  func() time.Duration
	logf   func(string, ...any)
	onSent func(addr string, s delivery.Sent)

	pingEvery, pingTimeout time.Duration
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
	return &handler{ctx: ctx, hub: hub, static: http.FileServerFS(static), clock: clock, logf: logf, onSent: onSent,
		pingEvery: pingEvery, pingTimeout: pingTimeout}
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
	hbCtx, stopHeartbeat := context.WithCancel(h.ctx)
	go h.heartbeat(hbCtx, c)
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
	stopHeartbeat()
	c.q.DropPending() // the browser is gone; nothing queued can reach it
	h.hub.Leave(c)
	c.Close()
	<-c.done
	h.logf("connection from %s closed", c.addr)
}

// heartbeat pings c until ctx ends. A missing pong closes the connection,
// which ends serveWS's read loop and so frees the seat through the normal
// Leave path. Pongs are processed by that read loop.
func (h *handler) heartbeat(ctx context.Context, c *client) {
	t := time.NewTicker(h.pingEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		pctx, cancel := context.WithTimeout(ctx, h.pingTimeout)
		err := c.conn.Ping(pctx)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				h.logf("%s: no answer to ping within %v; closing", c.addr, h.pingTimeout)
			}
			c.conn.CloseNow()
			return
		}
	}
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
	// Closed or broken means the connection is already going away (a tick can
	// race a disconnect); nothing to do. Full means the browser stopped
	// reading: skipping a gameplay message would break ordering, so end it.
	if err := c.q.Push(b, hold); errors.Is(err, delivery.ErrFull) {
		c.logf("%s: %v; closing the connection", c.addr, err)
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
