package room

import (
	"bytes"
	"testing"
)

func tankX(t *testing.T, state map[string]any, id string) float64 {
	t.Helper()
	for _, v := range state["tanks"].([]any) {
		tk := v.(map[string]any)
		if tk["id"] == id {
			return num(tk, "x")
		}
	}
	t.Fatalf("no tank %s in %v", id, state)
	return 0
}

func lastOfType(t *testing.T, msgs []map[string]any, typ string) map[string]any {
	t.Helper()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i]["type"] == typ {
			return msgs[i]
		}
	}
	t.Fatalf("no %s in %v", typ, types(msgs))
	return nil
}

func TestInputMovesOwnTankOnlyForCurrentRound(t *testing.T) {
	r, _, p1, p2 := pair(t, nil)
	r.Handle(p1, []byte(`{"type":"input","roundId":1,"drive":1,"turn":0}`), 0)
	r.Handle(p2, []byte(`{"type":"input","roundId":9,"drive":1,"turn":0}`), 0) // stale round
	for i := 0; i < 3; i++ {
		r.Tick()
	}
	st := lastOfType(t, p1.take(t), "state")
	p2.take(t)
	if x := tankX(t, st, "P1"); x <= 160 {
		t.Errorf("P1 x = %v, want it to have driven forward", x)
	}
	if x := tankX(t, st, "P2"); x != 800 {
		t.Errorf("P2 x = %v, want 800 (stale input ignored)", x)
	}

	r.Handle(p1, []byte(`{"type":"input","roundId":1,"drive":0,"turn":0}`), 0)
	for i := 0; i < 3; i++ {
		r.Tick()
	}
	x := tankX(t, lastOfType(t, p1.take(t), "state"), "P1")
	for i := 0; i < 3; i++ {
		r.Tick()
	}
	if x2 := tankX(t, lastOfType(t, p1.take(t), "state"), "P1"); x2 != x {
		t.Errorf("P1 kept moving after release: %v -> %v", x, x2)
	}
}

// A shell owned by P1 bounces off the left wall and comes back into P1 in the
// same tick: the bounce must precede the end in the stream (plan §4).
func TestBounceThenEndInSameTickThenFreeze(t *testing.T) {
	r, s, p1, p2 := pair(t, nil)
	r.world.Tank("P1").X = 31
	r.world.AddShell("P1", 7, 270, -320, 0)

	r.Tick()
	raw1, raw2 := p1.msgs, p2.msgs
	if len(raw1) != len(raw2) {
		t.Fatalf("P1 got %d messages, P2 got %d", len(raw1), len(raw2))
	}
	for i := range raw1 {
		if !bytes.Equal(raw1[i], raw2[i]) {
			t.Errorf("message %d differs between players", i)
		}
	}
	got := p1.take(t)
	p2.take(t)
	if !equal(types(got), []string{"bounce", "end"}) {
		t.Fatalf("got %v, want [bounce end]", types(got))
	}
	end := got[1]
	if end["winner"] != "P2" || end["shooter"] != "P1" || end["eliminated"] != "P1" ||
		num(end, "seq") != num(got[0], "seq")+1 || num(end, "roundId") != 1 {
		t.Errorf("end = %v", end)
	}
	for _, v := range end["tanks"].([]any) {
		tk := v.(map[string]any)
		if alive := tk["alive"].(bool); alive != (tk["id"] == "P2") {
			t.Errorf("tank %v alive = %v", tk["id"], alive)
		}
	}

	for i := 0; i < 5; i++ {
		r.Tick()
	}
	r.Handle(p1, []byte(`{"type":"fire","roundId":1}`), 0)
	r.Handle(p1, []byte(`{"type":"input","roundId":1,"drive":1,"turn":0}`), 0)
	r.Tick()
	if len(p1.msgs)+len(p2.msgs) != 0 {
		t.Fatalf("finished round still sent %d messages", len(p1.msgs)+len(p2.msgs))
	}

	// Late confirmations for the just-finished round still count.
	r.Handle(p1, []byte(`{"type":"bounceDrawn","runId":"run-1","roundId":1,"bounceId":1}`), 10)
	r.Handle(p2, []byte(`{"type":"bounceDrawn","runId":"run-1","roundId":1,"bounceId":1}`), 20)
	if len(s.rows) != 1 || s.rows[0].Status() != "complete" {
		t.Errorf("rows = %+v", s.rows)
	}
}

func TestSameTickDoubleHitEndsInDraw(t *testing.T) {
	r, _, p1, p2 := pair(t, nil)
	r.world.AddShell("P1", 772, 270, 320, 0)
	r.world.AddShell("P2", 184, 270, -320, 0)
	r.Tick()
	end := lastOfType(t, p1.take(t), "end")
	p2.take(t)
	for _, k := range []string{"winner", "shooter", "eliminated"} {
		if v, ok := end[k]; !ok || v != nil {
			t.Errorf("draw %s = %v (present %v), want null", k, v, ok)
		}
	}
}

func finishRound(t *testing.T, r *Room, p1, p2 *fakeClient) {
	t.Helper()
	r.world.AddShell("P1", 772, 270, 320, 0) // hits P2 this tick
	r.Tick()
	lastOfType(t, p1.take(t), "end")
	p2.take(t)
}

func TestRestartValidation(t *testing.T) {
	tests := []struct {
		name   string
		player string // "p1" or "p2"
		msg    string
	}{
		{"guest cannot restart", "p2", `{"type":"restart","roundId":1,"delayMs":0}`},
		{"stale round", "p1", `{"type":"restart","roundId":0,"delayMs":0}`},
		{"future round", "p1", `{"type":"restart","roundId":2,"delayMs":0}`},
		{"delay not offered", "p1", `{"type":"restart","roundId":1,"delayMs":150}`},
		{"negative delay", "p1", `{"type":"restart","roundId":1,"delayMs":-100}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, _, p1, p2 := pair(t, nil)
			finishRound(t, r, p1, p2)
			c := map[string]*fakeClient{"p1": p1, "p2": p2}[tt.player]
			r.Handle(c, []byte(tt.msg), 0)
			if len(p1.msgs)+len(p2.msgs) != 0 {
				t.Errorf("invalid restart produced %v", types(p1.take(t)))
			}
		})
	}
}

func TestRestartWhilePlayingIgnored(t *testing.T) {
	r, _, p1, p2 := pair(t, nil)
	r.Handle(p1, []byte(`{"type":"restart","roundId":1,"delayMs":0}`), 0)
	if len(p1.msgs)+len(p2.msgs) != 0 {
		t.Errorf("restart during play produced %v", types(p1.take(t)))
	}
}

func TestRestartStartsOneCleanRoundAtChosenDelay(t *testing.T) {
	r, _, p1, p2 := pair(t, nil)
	r.Handle(p1, []byte(`{"type":"input","roundId":1,"drive":1,"turn":1}`), 0) // still "held"
	r.Tick()
	finishRound(t, r, p1, p2)

	restart := []byte(`{"type":"restart","roundId":1,"delayMs":200}`)
	r.Handle(p1, restart, 0)
	r.Handle(p1, restart, 0) // double click
	g1, g2 := p1.take(t), p2.take(t)
	if !equal(types(g1), []string{"start"}) || !equal(types(g2), []string{"start"}) {
		t.Fatalf("after restart P1 got %v, P2 got %v, want one start each", types(g1), types(g2))
	}
	st := g1[0]
	if num(st, "roundId") != 2 || num(st, "delayMs") != 200 || st["runId"] != "run-1" || num(st, "tick") != 0 {
		t.Errorf("start = %v", st)
	}
	if n := len(st["shells"].([]any)); n != 0 {
		t.Errorf("start carries %d old shells", n)
	}
	for _, v := range st["tanks"].([]any) {
		tk := v.(map[string]any)
		if tk["alive"] != true {
			t.Errorf("tank %v not alive after restart", tk["id"])
		}
	}
	if tankX(t, st, "P1") != 160 || tankX(t, st, "P2") != 800 {
		t.Errorf("tanks not back at spawn: %v", st["tanks"])
	}

	// Held input from the old round was cleared; old-round input is ignored.
	r.Handle(p1, []byte(`{"type":"input","roundId":1,"drive":1,"turn":0}`), 0)
	for i := 0; i < 3; i++ {
		r.Tick()
	}
	if x := tankX(t, lastOfType(t, p1.take(t), "state"), "P1"); x != 160 {
		t.Errorf("P1 moved to x=%v from stale or leftover input", x)
	}
	if r.nextDelay != 200 {
		t.Errorf("nextDelay = %d, want the restart's 200", r.nextDelay)
	}
}

func TestRestartNeedsBothPlayers(t *testing.T) {
	r, _, p1, p2 := pair(t, nil)
	finishRound(t, r, p1, p2)
	r.Leave(p2) // new run; the survivor waits
	p1.take(t)
	r.Handle(p1, []byte(`{"type":"restart","roundId":1,"delayMs":0}`), 0)
	if len(p1.msgs) != 0 {
		t.Errorf("restart with one player produced %v", types(p1.take(t)))
	}
}
