package room

import (
	"fmt"
	"testing"
	"time"
)

type held struct {
	msg  map[string]any
	hold time.Duration
}

// takeHeld is take() plus the hold the room asked for on each message.
func (f *fakeClient) takeHeld(t *testing.T) []held {
	t.Helper()
	holds := f.holds
	msgs := f.take(t)
	out := make([]held, len(msgs))
	for i, m := range msgs {
		out[i] = held{m, holds[i]}
	}
	return out
}

func setDelay(r *Room, c *fakeClient, ms int) {
	r.Handle(c, []byte(fmt.Sprintf(`{"type":"setDelay","delayMs":%d}`, ms)), 0)
}

// Plan §4: P1 gets everything at once; P2's start, state, bounce and end are
// held for the round's delay; welcome and lobby are never held (P2's queue
// still keeps a lobby behind anything held before it).
func TestP2GameplayHeldForTheRoundsDelay(t *testing.T) {
	r, _ := newRoom(nil)
	p1, p2 := &fakeClient{name: "p1"}, &fakeClient{name: "p2"}
	r.Join(p1)
	setDelay(r, p1, 200)
	p1.take(t)
	r.Join(p2)
	r.world.AddShell("P1", 952, 100, 320, 0) // bounces on tick 1
	for i := 0; i < 3; i++ {                 // state on tick 3
		r.Tick()
	}
	r.world.AddShell("P1", 772, 270, 320, 0) // hits P2: end
	r.Tick()

	gameplay := []string{"start", "bounce", "state", "end"}
	for _, c := range []struct {
		client *fakeClient
		hold   time.Duration
		want   []string
	}{
		{p1, 0, gameplay},
		{p2, 200 * time.Millisecond, append([]string{"welcome"}, gameplay...)},
	} {
		var typs []string
		for _, h := range c.client.takeHeld(t) {
			typ := h.msg["type"].(string)
			typs = append(typs, typ)
			want := c.hold
			if typ == "welcome" {
				want = 0
			} else if num(h.msg, "delayMs") != 200 {
				t.Errorf("%s: %s delayMs = %v, want 200", c.client.name, typ, h.msg["delayMs"])
			}
			if h.hold != want {
				t.Errorf("%s: %s hold = %v, want %v", c.client.name, typ, h.hold, want)
			}
		}
		if !equal(typs, c.want) {
			t.Errorf("%s got %v, want %v", c.client.name, typs, c.want)
		}
	}

	// A rematch at 0 ms: P2's start is no longer held.
	r.Handle(p1, []byte(`{"type":"restart","roundId":1,"delayMs":0}`), 0)
	if h := p2.takeHeld(t); len(h) != 1 || h[0].msg["type"] != "start" || h[0].hold != 0 {
		t.Errorf("P2 after a restart at 0 ms got %+v", h)
	}
}

func TestSetDelay(t *testing.T) {
	tests := []struct {
		name      string
		finish    bool   // finish round 1 first (otherwise it is being played)
		alone     bool   // only P1 is in the room (waiting)
		from      string // "p1" or "p2"
		delay     int
		wantNext  int
		wantP1    bool // P1 gets a lobby
		wantP2    bool // P2 gets a lobby
		wantError bool // the lobby carries a message for the sender
	}{
		{name: "host while waiting", alone: true, from: "p1", delay: 100, wantNext: 100, wantP1: true},
		{name: "host after a round, echoed to both", finish: true, from: "p1", delay: 200,
			wantNext: 200, wantP1: true, wantP2: true},
		{name: "host during play is refused", from: "p1", delay: 100, wantNext: 0, wantP1: true, wantError: true},
		{name: "guest is refused", finish: true, from: "p2", delay: 100, wantNext: 0, wantP2: true, wantError: true},
		{name: "unoffered value is refused", finish: true, from: "p1", delay: 150, wantNext: 0,
			wantP1: true, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, _ := newRoom(nil)
			p1, p2 := &fakeClient{name: "p1"}, &fakeClient{name: "p2"}
			r.Join(p1)
			if !tt.alone {
				r.Join(p2)
			}
			p1.take(t)
			p2.take(t)
			if tt.finish {
				finishRound(t, r, p1, p2)
			}
			sender := map[string]*fakeClient{"p1": p1, "p2": p2}[tt.from]
			setDelay(r, sender, tt.delay)

			if r.nextDelay != tt.wantNext {
				t.Errorf("nextDelay = %d, want %d", r.nextDelay, tt.wantNext)
			}
			for _, c := range []struct {
				f    *fakeClient
				want bool
				id   string
			}{{p1, tt.wantP1, "P1"}, {p2, tt.wantP2, "P2"}} {
				got := c.f.takeHeld(t)
				if !c.want {
					if len(got) != 0 {
						t.Errorf("%s got %d messages, want none", c.id, len(got))
					}
					continue
				}
				if len(got) != 1 {
					t.Fatalf("%s got %d messages, want one lobby", c.id, len(got))
				}
				l := got[0]
				if l.msg["type"] != "lobby" || num(l.msg, "nextDelay") != float64(tt.wantNext) ||
					l.msg["playerId"] != c.id || l.msg["host"] != (c.id == "P1") || l.hold != 0 {
					t.Errorf("%s lobby = %v (hold %v)", c.id, l.msg, l.hold)
				}
				if _, hasMsg := l.msg["message"]; hasMsg != tt.wantError {
					t.Errorf("%s lobby message present = %v, want %v", c.id, hasMsg, tt.wantError)
				}
			}
		})
	}
}

func TestDelayChosenWhileWaitingAppliesToFirstRound(t *testing.T) {
	r, _ := newRoom(nil)
	p1, p2 := &fakeClient{}, &fakeClient{}
	r.Join(p1)
	setDelay(r, p1, 100)
	r.Join(p2)
	st := lastOfType(t, p2.take(t), "start")
	if num(st, "delayMs") != 100 {
		t.Errorf("first round delayMs = %v, want 100", st["delayMs"])
	}
}

func TestLeaveDropsSurvivorsQueuedMessages(t *testing.T) {
	r, _, p1, p2 := pair(t, nil)
	r.Leave(p1)
	if p2.drops != 1 {
		t.Errorf("survivor DropPending calls = %d, want 1", p2.drops)
	}
	if l := p2.take(t); len(l) != 1 || l[0]["type"] != "lobby" {
		t.Errorf("survivor got %v after the drop", types(l))
	}
}

func TestIncompleteRowsTimeOutAfterFiveSeconds(t *testing.T) {
	clk := &fakeClock{now: time.Second}
	r, s := newRoomClock(nearWall, clk)
	p1, p2 := &fakeClient{}, &fakeClient{}
	r.Join(p1)
	r.Join(p2)
	r.Tick() // bounce 1 opens at t = 1 s
	r.Handle(p1, []byte(`{"type":"bounceDrawn","runId":"run-1","roundId":1,"bounceId":1}`), clk.now)

	finishRound(t, r, p1, p2) // the room is no longer playing; expiry must still run
	clk.now = 6*time.Second - time.Millisecond
	r.Tick()
	if len(s.rows) != 0 {
		t.Fatalf("row expired early: %+v", s.rows)
	}
	clk.now = 6 * time.Second
	r.Tick()
	if len(s.rows) != 1 || s.rows[0].Status() != "missing_p2" {
		t.Fatalf("rows = %+v, want one missing_p2 row", s.rows)
	}
	r.Handle(p2, []byte(`{"type":"bounceDrawn","runId":"run-1","roundId":1,"bounceId":1}`), clk.now)
	if len(s.rows) != 1 {
		t.Error("a late confirmation after the timeout wrote another row")
	}
}
