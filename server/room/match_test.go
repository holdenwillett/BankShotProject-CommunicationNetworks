package room

import (
	"fmt"
	"strings"
	"testing"

	"bankshot/server/measure"
)

// matchRoom seats P1 and P2 on the open table with matches first to firstTo
// (0: the default) and returns P1's start of round 1.
func matchRoom(t *testing.T, firstTo int) (*Room, *fakeClient, *fakeClient, map[string]any) {
	t.Helper()
	cfg := mapConfig(t, "open-table")
	cfg.FirstTo = firstTo
	r, err := New(cfg, measure.NewLog(&sink{}))
	if err != nil {
		t.Fatal(err)
	}
	p1, p2 := &fakeClient{name: "p1"}, &fakeClient{name: "p2"}
	r.Join(p1)
	r.Join(p2)
	st := lastOfType(t, p1.take(t), "start")
	p2.take(t)
	return r, p1, p2, st
}

// playRound ends the live round: "P1" or "P2" wins it, "draw" hits both
// tanks in the same tick. It returns the end message P1 received.
func playRound(t *testing.T, r *Room, p1, p2 *fakeClient, outcome string) map[string]any {
	t.Helper()
	a, b := r.world.Tank("P1"), r.world.Tank("P2")
	switch outcome {
	case "P1":
		r.world.AddShell("P1", b.X-28, b.Y, 320, 0)
	case "P2":
		r.world.AddShell("P2", a.X+28, a.Y, -320, 0)
	case "draw":
		r.world.AddShell("P1", b.X-28, b.Y, 320, 0)
		r.world.AddShell("P2", a.X+24, a.Y, -320, 0)
	default:
		t.Fatalf("unknown outcome %q", outcome)
	}
	r.Tick()
	end := lastOfType(t, p1.take(t), "end")
	p2.take(t)
	return end
}

// restartAt is the host's Restart (Next round / New match) for the round that
// just finished, asking for delayMs. It returns what P1 received.
func restartAt(t *testing.T, r *Room, p1, p2 *fakeClient, delayMs int) []map[string]any {
	t.Helper()
	r.Handle(p1, []byte(fmt.Sprintf(`{"type":"restart","roundId":%d,"delayMs":%d}`, r.roundID, delayMs)), 0)
	got := p1.take(t)
	p2.take(t)
	return got
}

type matchView struct {
	firstTo, p1, p2 int
	winner          any // nil or "P1"/"P2"
}

func matchOf(t *testing.T, msg map[string]any) matchView {
	t.Helper()
	m, ok := msg["match"].(map[string]any)
	if !ok {
		t.Fatalf("%s has no match object: %v", msg["type"], msg)
	}
	score := m["score"].(map[string]any)
	return matchView{int(num(m, "firstTo")), int(num(score, "P1")), int(num(score, "P2")), m["winner"]}
}

func TestMatchScoresRoundsUntilFirstTo(t *testing.T) {
	tests := []struct {
		name     string
		firstTo  int
		outcomes []string
		winner   string
	}{
		{"first to 1", 1, []string{"P2"}, "P2"},
		{"draws score for nobody", 3, []string{"P1", "draw", "P2", "P1", "draw", "P1"}, "P1"},
		{"first to 5 sweep", 5, []string{"P2", "P2", "P2", "P2", "P2"}, "P2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, p1, p2, st := matchRoom(t, tt.firstTo)
			var p1Wins, p2Wins int
			for i, outcome := range tt.outcomes {
				if i > 0 {
					st = lastOfType(t, restartAt(t, r, p1, p2, 0), "start")
				}
				if got, want := matchOf(t, st), (matchView{tt.firstTo, p1Wins, p2Wins, nil}); got != want {
					t.Fatalf("round %d start match = %+v, want %+v", i+1, got, want)
				}
				switch outcome {
				case "P1":
					p1Wins++
				case "P2":
					p2Wins++
				}
				want := matchView{tt.firstTo, p1Wins, p2Wins, nil}
				if i == len(tt.outcomes)-1 {
					want.winner = tt.winner
				}
				if got := matchOf(t, playRound(t, r, p1, p2, outcome)); got != want {
					t.Fatalf("round %d (%s) end match = %+v, want %+v", i+1, outcome, got, want)
				}
			}
		})
	}
}

func TestDefaultMatchIsFirstToThree(t *testing.T) {
	cfg := mapConfig(t, "open-table")
	cfg.FirstTo = 0
	r, err := New(cfg, measure.NewLog(&sink{}))
	if err != nil {
		t.Fatal(err)
	}
	p1, p2 := &fakeClient{name: "p1"}, &fakeClient{name: "p2"}
	r.Join(p1)
	if w := p1.take(t)[0]; w["type"] != "welcome" || w["nextFirstTo"] != float64(DefaultFirstTo) {
		t.Errorf("welcome = %v, want nextFirstTo %d", w, DefaultFirstTo)
	}
	r.Join(p2)
	if got := matchOf(t, lastOfType(t, p1.take(t), "start")); got.firstTo != 3 {
		t.Errorf("first match is first to %d, want 3", got.firstTo)
	}
}

func TestNewMatchResetsScoreAndAppliesSettings(t *testing.T) {
	r, p1, p2, _ := matchRoom(t, 1)
	playRound(t, r, p1, p2, "P1") // P1 wins the match 1–0

	for _, msg := range []string{
		`{"type":"setFirstTo","firstTo":3}`,
		`{"type":"setDelay","delayMs":200}`,
		`{"type":"setMap","mapId":"center-block"}`,
	} {
		r.Handle(p1, []byte(msg), 0)
		for _, c := range []*fakeClient{p1, p2} {
			l := lastOfType(t, c.take(t), "lobby")
			if _, refused := l["message"]; refused {
				t.Fatalf("%s after the match was refused: %v", msg, l)
			}
		}
	}
	st := lastOfType(t, restartAt(t, r, p1, p2, 200), "start")
	if got, want := matchOf(t, st), (matchView{3, 0, 0, nil}); got != want {
		t.Errorf("new match = %+v, want %+v", got, want)
	}
	if num(st, "roundId") != 2 || num(st, "delayMs") != 200 || startMap(t, st)["id"] != "center-block" {
		t.Errorf("new match start = round %v, delay %v, map %v; want 2, 200, center-block",
			st["roundId"], st["delayMs"], startMap(t, st)["id"])
	}
}

func TestSettingsAreLockedDuringAMatch(t *testing.T) {
	tests := []struct {
		name, msg, field string
		want             any // the unchanged value in the refusal's lobby
	}{
		{"delay", `{"type":"setDelay","delayMs":200}`, "nextDelay", float64(0)},
		{"map", `{"type":"setMap","mapId":"center-block"}`, "nextMap", "open-table"},
		{"first to", `{"type":"setFirstTo","firstTo":5}`, "nextFirstTo", float64(3)},
	}
	for _, tt := range tests {
		for _, between := range []bool{false, true} {
			name := tt.name + " during play"
			if between {
				name = tt.name + " between rounds"
			}
			t.Run(name, func(t *testing.T) {
				r, p1, p2, _ := matchRoom(t, 3)
				if between {
					playRound(t, r, p1, p2, "P1") // 1–0, match goes on
				}
				r.Handle(p1, []byte(tt.msg), 0)
				got := p1.takeHeld(t)
				if len(got) != 1 || got[0].msg["type"] != "lobby" {
					t.Fatalf("host got %v, want one lobby", got)
				}
				l := got[0].msg
				if m, _ := l["message"].(string); !strings.Contains(m, "between matches") {
					t.Errorf("refusal message = %q, want it to say between matches", m)
				}
				if l[tt.field] != tt.want {
					t.Errorf("%s = %v, want unchanged %v", tt.field, l[tt.field], tt.want)
				}
				if n := len(p2.take(t)); n != 0 {
					t.Errorf("guest got %d messages for a refused change", n)
				}
			})
		}
	}
}

func TestNextRoundKeepsTheMatchDelay(t *testing.T) {
	r, p1, p2, _ := matchRoom(t, 3)
	playRound(t, r, p1, p2, "P2")
	st := lastOfType(t, restartAt(t, r, p1, p2, 200), "start") // a client asking for another delay mid-match
	if num(st, "delayMs") != 0 || r.nextDelay != 0 {
		t.Errorf("round 2 delay = %v (nextDelay %d), want the match's 0 ms", st["delayMs"], r.nextDelay)
	}
	if got := matchOf(t, st); got != (matchView{3, 0, 1, nil}) {
		t.Errorf("round 2 match = %+v, want the score carried over", got)
	}
}

func TestSetFirstTo(t *testing.T) {
	tests := []struct {
		name      string
		from      string
		firstTo   int
		wantNext  float64
		wantError bool
	}{
		{"host picks 5 while waiting", "p1", 5, 5, false},
		{"host picks 1 while waiting", "p1", 1, 1, false},
		{"2 is not offered", "p1", 2, 3, true},
		{"0 is not offered", "p1", 0, 3, true},
		{"guest is refused", "p2", 5, 3, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := mapConfig(t, "open-table")
			cfg.FirstTo = 3
			r, err := New(cfg, measure.NewLog(&sink{}))
			if err != nil {
				t.Fatal(err)
			}
			p1, p2 := &fakeClient{name: "p1"}, &fakeClient{name: "p2"}
			r.Join(p1)
			p1.take(t)
			sender := p1
			if tt.from == "p2" {
				// A guest only exists with a match on, so finish one first.
				r.Join(p2)
				p1.take(t)
				p2.take(t)
				for i := 0; i < 3; i++ {
					if i > 0 {
						restartAt(t, r, p1, p2, 0)
					}
					playRound(t, r, p1, p2, "P1")
				}
				sender = p2
			}
			r.Handle(sender, []byte(fmt.Sprintf(`{"type":"setFirstTo","firstTo":%d}`, tt.firstTo)), 0)
			l := lastOfType(t, sender.take(t), "lobby")
			if l["nextFirstTo"] != tt.wantNext {
				t.Errorf("nextFirstTo = %v, want %v", l["nextFirstTo"], tt.wantNext)
			}
			if _, refused := l["message"]; refused != tt.wantError {
				t.Errorf("refused = %v, want %v (%v)", refused, tt.wantError, l)
			}
		})
	}
}

func TestLeavingEndsTheMatch(t *testing.T) {
	r, p1, p2, _ := matchRoom(t, 3)
	playRound(t, r, p1, p2, "P1")
	r.Leave(p2)
	p1.take(t)
	// Waiting for a new opponent is between matches: settings may change.
	r.Handle(p1, []byte(`{"type":"setFirstTo","firstTo":5}`), 0)
	if l := lastOfType(t, p1.take(t), "lobby"); l["nextFirstTo"] != float64(5) {
		t.Fatalf("setFirstTo while waiting: %v", l)
	}
	p3 := &fakeClient{name: "p3"}
	r.Join(p3)
	if got := matchOf(t, lastOfType(t, p1.take(t), "start")); got != (matchView{5, 0, 0, nil}) {
		t.Errorf("new pairing's match = %+v, want a fresh first to 5", got)
	}
}

func TestNewRejectsAnUnofferedFirstTo(t *testing.T) {
	cfg := mapConfig(t, "open-table")
	cfg.FirstTo = 2
	if _, err := New(cfg, measure.NewLog(&sink{})); err == nil || !strings.Contains(err.Error(), "FirstTo") {
		t.Errorf("New with FirstTo 2: err = %v, want a FirstTo error", err)
	}
}
