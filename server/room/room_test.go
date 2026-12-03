package room

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"bankshot/server/game"
	"bankshot/server/measure"
)

type fakeClient struct {
	name   string
	msgs   [][]byte
	holds  []time.Duration // hold requested for each message in msgs
	drops  int             // DropPending calls
	closed bool
}

func (f *fakeClient) Send(b []byte, hold time.Duration) {
	f.msgs = append(f.msgs, b)
	f.holds = append(f.holds, hold)
}
func (f *fakeClient) Close()       { f.closed = true }
func (f *fakeClient) DropPending() { f.drops++ }

// take returns and clears the messages received so far, decoded.
func (f *fakeClient) take(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, b := range f.msgs {
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%s got invalid JSON %s: %v", f.name, b, err)
		}
		out = append(out, m)
	}
	f.msgs, f.holds = nil, nil
	return out
}

// fakeClock is the room's server clock in tests.
type fakeClock struct{ now time.Duration }

func (c *fakeClock) read() time.Duration { return c.now }

type sink struct{ rows []measure.Row }

func (s *sink) Write(r measure.Row) { s.rows = append(s.rows, r) }

// One tick moves a 320 u/s shell 5.33 units, so a test shell 3 units from the
// right wall's contact line (x = 955) bounces on the first tick.
var nearWall = &TestShell{X: 952, Y: 270, VX: 320, VY: 0}

func newRoom(ts *TestShell) (*Room, *sink) { return newRoomClock(ts, &fakeClock{}) }

func newRoomClock(ts *TestShell, clk *fakeClock) (*Room, *sink) {
	n := 0
	s := &sink{}
	r, err := New(Config{
		Clock:         clk.read,
		RowTimeout:    5 * time.Second,
		Game:          oneHitGame(),
		TickRate:      60,
		SnapshotEvery: 3,
		TestShell:     ts,
		// First to 1: every round is a whole match, so these tests may change
		// settings between rounds (match_test.go covers longer matches).
		FirstTo:  1,
		NewRunID: func() string { n++; return fmt.Sprintf("run-%d", n) },
		Logf:     func(string, ...any) {},
	}, measure.NewLog(s))
	if err != nil {
		panic(err) // test setup only
	}
	return r, s
}

func types(msgs []map[string]any) []string {
	var out []string
	for _, m := range msgs {
		out = append(out, m["type"].(string))
	}
	return out
}

func equal(a, b []string) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

func num(m map[string]any, k string) float64 { return m[k].(float64) }

func pair(t *testing.T, ts *TestShell) (*Room, *sink, *fakeClient, *fakeClient) {
	t.Helper()
	r, s := newRoom(ts)
	p1, p2 := &fakeClient{name: "p1"}, &fakeClient{name: "p2"}
	r.Join(p1)
	r.Join(p2)
	p1.take(t)
	p2.take(t)
	return r, s, p1, p2
}

func TestJoinSeatsAndStartsRound(t *testing.T) {
	r, _ := newRoom(nil)
	p1, p2 := &fakeClient{name: "p1"}, &fakeClient{name: "p2"}

	r.Join(p1)
	got := p1.take(t)
	if len(got) != 1 {
		t.Fatalf("P1 got %v", types(got))
	}
	w := got[0]
	if w["type"] != "welcome" || w["playerId"] != "P1" || w["host"] != true ||
		w["runId"] != "run-1" || w["room"] != "waiting" || num(w, "nextDelay") != 0 {
		t.Errorf("P1 welcome = %v", w)
	}
	r.Tick() // waiting: nothing happens
	if len(p1.msgs) != 0 {
		t.Fatalf("tick while waiting sent %d messages", len(p1.msgs))
	}

	r.Join(p2)
	g2 := p2.take(t)
	if !equal(types(g2), []string{"welcome", "start"}) {
		t.Fatalf("P2 got %v", types(g2))
	}
	if g2[0]["playerId"] != "P2" || g2[0]["host"] != false || g2[0]["runId"] != "run-1" {
		t.Errorf("P2 welcome = %v", g2[0])
	}
	g1 := p1.take(t)
	if !equal(types(g1), []string{"start"}) {
		t.Fatalf("P1 got %v", types(g1))
	}
	st := g1[0]
	if st["runId"] != "run-1" || num(st, "roundId") != 1 || num(st, "seq") != 1 ||
		num(st, "tick") != 0 || num(st, "delayMs") != 0 {
		t.Errorf("start header = %v", st)
	}
	arena := st["arena"].(map[string]any)
	if num(arena, "width") != 960 || num(arena, "height") != 540 ||
		num(arena, "tankRadius") != 18 || num(arena, "shellRadius") != 5 {
		t.Errorf("arena = %v", arena)
	}
	if n := len(st["tanks"].([]any)); n != 2 {
		t.Errorf("start has %d tanks", n)
	}
	if n := len(st["shells"].([]any)); n != 0 {
		t.Errorf("start has %d shells without a test shell", n)
	}
}

func TestStartIncludesTestShell(t *testing.T) {
	r, _ := newRoom(nearWall)
	p1, p2 := &fakeClient{}, &fakeClient{}
	r.Join(p1)
	r.Join(p2)
	st := p1.take(t)[1]
	shells := st["shells"].([]any)
	if len(shells) != 1 {
		t.Fatalf("shells = %v", shells)
	}
	sh := shells[0].(map[string]any)
	if num(sh, "x") != 952 || num(sh, "vx") != 320 || sh["owner"] != "P1" {
		t.Errorf("test shell = %v", sh)
	}
}

func TestThirdClientGetsFullAndIsClosed(t *testing.T) {
	r, _, p1, p2 := pair(t, nil)
	p3 := &fakeClient{name: "p3"}
	r.Join(p3)
	got := p3.take(t)
	if len(got) != 1 || got[0]["type"] != "full" || got[0]["message"] == "" {
		t.Fatalf("P3 got %v", got)
	}
	if !p3.closed {
		t.Error("P3 not closed")
	}
	if len(p1.msgs)+len(p2.msgs) != 0 {
		t.Error("seated players were told about the rejected client")
	}
	r.Leave(p3) // its socket closing later must not disturb the room
	if len(p1.msgs)+len(p2.msgs) != 0 {
		t.Error("leave of the rejected client affected the room")
	}
}

func TestBounceSentInSameTickAndBothAcksLogged(t *testing.T) {
	r, s, p1, p2 := pair(t, nearWall)

	r.Tick()
	b1, b2 := p1.msgs, p2.msgs
	if len(b1) != 1 || len(b2) != 1 || !bytes.Equal(b1[0], b2[0]) {
		t.Fatalf("tick 1 sent P1 %d / P2 %d messages, want the same single bounce", len(b1), len(b2))
	}
	b := p1.take(t)[0]
	p2.take(t)
	if b["type"] != "bounce" || num(b, "bounceId") != 1 || num(b, "shellId") != 1 ||
		num(b, "x") != 955 || num(b, "vx") != -320 || num(b, "seq") != 2 || num(b, "tick") != 1 ||
		b["runId"] != "run-1" || num(b, "roundId") != 1 {
		t.Errorf("bounce = %v", b)
	}

	ack := func(c *fakeClient, at time.Duration) {
		r.Handle(c, []byte(`{"type":"bounceDrawn","runId":"run-1","roundId":1,"bounceId":1}`), at)
	}
	ack(p2, 40*time.Millisecond)
	if len(s.rows) != 0 {
		t.Fatal("row written after one ack")
	}
	ack(p2, 99*time.Millisecond) // duplicate
	ack(p1, 30*time.Millisecond)
	if len(s.rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(s.rows))
	}
	got := s.rows[0].Record()
	want := []string{"run-1", "1", "1", "0", "30.000", "40.000", "10.000", "complete", ""} // no map pool
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("row = %v, want %v", got, want)
	}
}

func TestStateEverySnapshotEveryTicks(t *testing.T) {
	r, _, p1, _ := pair(t, nil)
	var states []float64
	for i := 0; i < 7; i++ {
		r.Tick()
	}
	lastSeq := 1.0 // start
	for _, m := range p1.take(t) {
		if m["type"] == "state" {
			states = append(states, num(m, "tick"))
		}
		if num(m, "seq") <= lastSeq {
			t.Errorf("seq %v after %v", m["seq"], lastSeq)
		}
		lastSeq = num(m, "seq")
	}
	if fmt.Sprint(states) != "[3 6]" {
		t.Errorf("state ticks = %v, want [3 6]", states)
	}
}

func TestFireOnlyForCurrentRound(t *testing.T) {
	r, _, p1, p2 := pair(t, nil)
	r.Handle(p2, []byte(`{"type":"fire","roundId":7}`), 0) // stale round
	r.Handle(p1, []byte(`{"type":"fire","roundId":1}`), 0)
	for i := 0; i < 3; i++ {
		r.Tick()
	}
	msgs := p1.take(t)
	st := msgs[len(msgs)-1]
	shells := st["shells"].([]any)
	if st["type"] != "state" || len(shells) != 1 || shells[0].(map[string]any)["owner"] != "P1" {
		t.Fatalf("state after fire = %v", st)
	}
}

func TestIgnoresMalformedAndUnseated(t *testing.T) {
	r, s, p1, p2 := pair(t, nearWall)
	r.Tick()
	p1.take(t)
	p2.take(t)
	stranger := &fakeClient{}
	r.Handle(stranger, []byte(`{"type":"bounceDrawn","runId":"run-1","roundId":1,"bounceId":1}`), 1)
	r.Handle(p1, []byte(`not json`), 1)
	r.Handle(p1, []byte(`{"type":"bogus"}`), 1)
	r.Handle(p1, []byte(`{"type":"bounceDrawn","runId":"run-1","roundId":1,"bounceId":99}`), 1)
	r.Shutdown()
	if len(s.rows) != 1 || s.rows[0].Status() != "missing_both" {
		t.Fatalf("rows = %+v, want one missing_both row", s.rows)
	}
	if len(p1.msgs)+len(p2.msgs) != 0 || len(stranger.msgs) != 0 {
		t.Error("ignored messages produced replies")
	}
}

func TestLeavePromotesSurvivorAndStartsFreshRun(t *testing.T) {
	r, s, p1, p2 := pair(t, nearWall)
	r.Tick() // bounce 1 of run-1, nobody confirms
	p1.take(t)
	p2.take(t)

	r.Leave(p1)
	if len(s.rows) != 1 || s.rows[0].RunID != "run-1" || s.rows[0].Status() != "missing_both" {
		t.Fatalf("teardown rows = %+v", s.rows)
	}
	got := p2.take(t)
	if len(got) != 1 {
		t.Fatalf("survivor got %v", types(got))
	}
	l := got[0]
	if l["type"] != "lobby" || l["playerId"] != "P1" || l["host"] != true ||
		l["runId"] != "run-2" || l["room"] != "waiting" || l["message"] == "" {
		t.Errorf("survivor lobby = %v", l)
	}
	if r.RunID() != "run-2" {
		t.Errorf("RunID() = %s", r.RunID())
	}
	r.Tick()
	if len(p2.msgs) != 0 {
		t.Error("tick after cancel still simulated")
	}

	p3 := &fakeClient{name: "p3"}
	r.Join(p3)
	g3 := p3.take(t)
	if !equal(types(g3), []string{"welcome", "start"}) || g3[0]["playerId"] != "P2" || g3[0]["runId"] != "run-2" {
		t.Fatalf("newcomer got %v", g3)
	}
	st := g3[1]
	if num(st, "roundId") != 1 || num(st, "seq") != 1 {
		t.Errorf("new run start = %v", st)
	}
	g2 := p2.take(t)
	if !equal(types(g2), []string{"start"}) {
		t.Fatalf("survivor got %v", types(g2))
	}
	r.Tick()
	b := p2.take(t)[0]
	if b["type"] != "bounce" || num(b, "bounceId") != 1 || b["runId"] != "run-2" {
		t.Errorf("first bounce of new run = %v", b)
	}
}

func TestLeaveOfP2KeepsHost(t *testing.T) {
	r, _, p1, p2 := pair(t, nil)
	r.Leave(p2)
	l := p1.take(t)[0]
	if l["type"] != "lobby" || l["playerId"] != "P1" || l["host"] != true || l["runId"] != "run-2" {
		t.Errorf("lobby = %v", l)
	}
	r.Leave(p1)
	r.Join(p2) // empty room: the next browser is P1 of a fresh run
	w := p2.take(t)[0]
	if w["playerId"] != "P1" || w["runId"] != "run-3" {
		t.Errorf("welcome into empty room = %v", w)
	}
}

// Review finding 5: a bad config must be an error at construction, not an
// infinite dt or a division by zero on the first tick.
func TestNewRejectsBadConfig(t *testing.T) {
	good := func() Config {
		return Config{Game: oneHitGame(), TickRate: 60, SnapshotEvery: 3,
			NewRunID: func() string { return "run" }}
	}
	tests := []struct {
		name    string
		edit    func(*Config)
		nilLog  bool
		wantErr string
	}{
		{"valid", func(*Config) {}, false, ""},
		{"zero tick rate", func(c *Config) { c.TickRate = 0 }, false, "TickRate"},
		{"negative tick rate", func(c *Config) { c.TickRate = -60 }, false, "TickRate"},
		{"zero snapshot interval", func(c *Config) { c.SnapshotEvery = 0 }, false, "SnapshotEvery"},
		{"no run ID generator", func(c *Config) { c.NewRunID = nil }, false, "NewRunID"},
		{"negative row timeout", func(c *Config) { c.RowTimeout = -1 }, false, "RowTimeout"},
		{"no log", func(*Config) {}, true, "log"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := good()
			tt.edit(&cfg)
			log := measure.NewLog(&sink{})
			if tt.nilLog {
				log = nil
			}
			r, err := New(cfg, log)
			if tt.wantErr == "" {
				if err != nil || r == nil {
					t.Fatalf("New() = %v, %v", r, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("New() error = %v, want one mentioning %s", err, tt.wantErr)
			}
		})
	}
}

// oneHitGame is the default game with one heart, so the room tests' single
// shot still ends a round. Hearts are tested in server/game.
func oneHitGame() game.Config {
	c := game.DefaultConfig()
	c.Hearts = 1
	return c
}
