package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"bankshot/server/delivery"
	"bankshot/server/game"
	"bankshot/server/measure"
	"bankshot/server/room"
)

type chanSink chan measure.Row

func (c chanSink) Write(r measure.Row) { c <- r }

// setup runs a real hub, ticking at 60 Hz, behind an httptest server.
func setup(t *testing.T) (url string, rows chanSink) {
	url, rows, _ = setupSent(t)
	return url, rows
}

// setupSent is setup that also reports every delivered message.
func setupSent(t *testing.T) (url string, rows chanSink, sent chan delivery.Sent) {
	return setupWith(t, nil)
}

// setupWith is setupSent with a hook to adjust the handler (e.g. ping timing).
func setupWith(t *testing.T, tweak func(*handler)) (url string, rows chanSink, sent chan delivery.Sent) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	rows = make(chanSink, 16)
	rm, err := room.New(room.Config{
		Game: game.DefaultConfig(), TickRate: 60, SnapshotEvery: 3,
		// 3 units from the right wall: bounces on the first tick.
		TestShell: &room.TestShell{X: 952, Y: 270, VX: 320},
		NewRunID:  func() string { return "run-it" },
	}, measure.NewLog(rows))
	if err != nil {
		t.Fatal(err)
	}
	hub := room.NewHub(rm, time.Second/60)
	hubDone := make(chan struct{})
	go func() { hub.Run(ctx); close(hubDone) }()

	start := time.Now()
	static := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>bankshot")}}
	sent = make(chan delivery.Sent, 1024)
	onSent := func(addr string, s delivery.Sent) {
		select {
		case sent <- s:
		default:
		}
	}
	// The server logs from connection goroutines that can outlive the test
	// (httptest does not wait for hijacked WebSockets), and logging to a
	// finished test is a data race. Stop forwarding once cleanup starts.
	var logMu sync.Mutex
	logDone := false
	logf := func(format string, args ...any) {
		logMu.Lock()
		defer logMu.Unlock()
		if !logDone {
			t.Logf(format, args...)
		}
	}
	h := NewHandler(ctx, hub, static, func() time.Duration { return time.Since(start) }, logf, onSent)
	if tweak != nil {
		tweak(h.(*handler))
	}
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		logMu.Lock()
		logDone = true
		logMu.Unlock()
		cancel()
		srv.Close()
		<-hubDone
	})
	return srv.URL, rows, sent
}

func dial(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http")+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func read(t *testing.T, c *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if typ != websocket.MessageText {
		t.Fatalf("got a binary frame")
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// readUntil skips messages (state snapshots) until one of type typ.
func readUntil(t *testing.T, c *websocket.Conn, typ string) map[string]any {
	t.Helper()
	for i := 0; i < 100; i++ {
		if m := read(t, c); m["type"] == typ {
			return m
		}
	}
	t.Fatalf("no %s message", typ)
	return nil
}

func send(t *testing.T, c *websocket.Conn, s string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, []byte(s)); err != nil {
		t.Fatal(err)
	}
}

func TestServesStaticPage(t *testing.T) {
	url, _ := setup(t)
	res, err := http.Get(url + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.Contains(string(b), "bankshot") {
		t.Fatalf("GET / = %d %q", res.StatusCode, b)
	}
}

// The first milestone end to end: two browsers, one bounce with the same ID on
// both, both confirmations in one complete row.
func TestOneBounceMeasuredEndToEnd(t *testing.T) {
	url, rows := setup(t)
	p1 := dial(t, url)
	if w := read(t, p1); w["type"] != "welcome" || w["playerId"] != "P1" {
		t.Fatalf("P1 welcome = %v", w)
	}
	p2 := dial(t, url)
	if w := read(t, p2); w["type"] != "welcome" || w["playerId"] != "P2" {
		t.Fatalf("P2 welcome = %v", w)
	}
	for _, c := range []*websocket.Conn{p1, p2} {
		if s := read(t, c); s["type"] != "start" || s["runId"] != "run-it" {
			t.Fatalf("start = %v", s)
		}
	}
	b1, b2 := readUntil(t, p1, "bounce"), readUntil(t, p2, "bounce")
	if b1["bounceId"] != b2["bounceId"] || b1["seq"] != b2["seq"] {
		t.Fatalf("bounces differ: %v vs %v", b1, b2)
	}

	confirm := `{"type":"bounceDrawn","runId":"run-it","roundId":1,"bounceId":1}`
	send(t, p1, confirm)
	send(t, p2, confirm)
	select {
	case r := <-rows:
		if r.Status() != "complete" || r.Key != (measure.Key{RunID: "run-it", RoundID: 1, BounceID: 1}) || r.P1 <= 0 || r.P2 <= 0 {
			t.Fatalf("row = %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no CSV row")
	}

	p3 := dial(t, url)
	if m := read(t, p3); m["type"] != "full" {
		t.Fatalf("third client got %v", m)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := p3.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Fatalf("third client not closed normally: %v", err)
	}
}

func TestDisconnectPromotesSurvivor(t *testing.T) {
	url, _ := setup(t)
	p1 := dial(t, url)
	read(t, p1)
	p2 := dial(t, url)
	read(t, p2)
	p1.Close(websocket.StatusNormalClosure, "")
	l := readUntil(t, p2, "lobby")
	if l["playerId"] != "P1" || l["host"] != true || l["room"] != "waiting" {
		t.Fatalf("lobby = %v", l)
	}
}

// Plan §6 "Selector and queue" end to end: with 100 ms chosen while waiting,
// P2's start reaches P2 at least ~100 ms after P1's, and the queue really held
// it that long.
func TestP2ReceivesStartAfterTheDelay(t *testing.T) {
	url, _, sent := setupSent(t)
	p1 := dial(t, url)
	read(t, p1) // welcome
	send(t, p1, `{"type":"setDelay","delayMs":100}`)
	if l := read(t, p1); l["type"] != "lobby" || l["nextDelay"] != float64(100) {
		t.Fatalf("setDelay echo = %v", l)
	}
	p2 := dial(t, url)
	read(t, p2) // welcome: never held

	if s := read(t, p1); s["type"] != "start" || s["delayMs"] != float64(100) {
		t.Fatalf("P1 start = %v", s)
	}
	t1 := time.Now()
	if s := read(t, p2); s["type"] != "start" {
		t.Fatalf("P2 got %v", s)
	}
	if gap := time.Since(t1); gap < 90*time.Millisecond {
		t.Errorf("P2's start arrived %v after P1's, want about 100 ms", gap)
	}

	timeout := time.After(5 * time.Second)
	for {
		select {
		case s := <-sent:
			if s.Hold == 0 {
				continue
			}
			if s.Hold != 100*time.Millisecond || s.Released-s.Enqueued < s.Hold {
				t.Fatalf("held message: hold %v, actually held %v", s.Hold, s.Released-s.Enqueued)
			}
			return
		case <-timeout:
			t.Fatal("no held message reported")
		}
	}
}

// Review finding 4: a tick can still broadcast to a browser whose queue was
// just closed on disconnect. That is normal and must not be logged as a stuck
// browser or touch the (already closing) connection.
func TestSendToClosedQueueIsSilent(t *testing.T) {
	var logs []string
	c := &client{addr: "192.168.50.107:1", logf: func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }}
	c.q = delivery.NewQueue(func() time.Duration { return 0 }, func([]byte) error { return nil }, nil)
	c.q.Close()
	c.Send([]byte(`{"type":"state"}`), 0) // c.conn is nil: closing it here would panic
	if len(logs) != 0 {
		t.Errorf("logged %q", logs)
	}
}

// Review finding 2: a browser that stops answering (laptop asleep, Wi-Fi gone)
// must not keep its seat. A client that never reads never answers pings.
func TestUnresponsiveClientLosesItsSeat(t *testing.T) {
	url, _, _ := setupWith(t, func(h *handler) {
		h.pingEvery = 50 * time.Millisecond
		h.pingTimeout = 100 * time.Millisecond
	})
	dial(t, url) // joins, then never reads again
	live := dial(t, url)
	if w := read(t, live); w["type"] != "welcome" {
		t.Fatalf("live client got %v", w)
	}
	l := readUntil(t, live, "lobby")
	if l["playerId"] != "P1" || l["host"] != true || l["room"] != "waiting" {
		t.Fatalf("after the silent client was dropped, lobby = %v", l)
	}
}
