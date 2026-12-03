package room

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"testing/fstest"

	"bankshot/server/game"
	"bankshot/server/maps"
	"bankshot/server/measure"
)

// defaultSpawns are the usual P1/P2 spawns in the test pools.
var defaultSpawns = []maps.Spawn{{ID: "P1", X: 160, Y: 270}, {ID: "P2", X: 800, Y: 270, Heading: math.Pi}}

// loadPool loads ms through maps.Load, as the server loads maps.json.
func loadPool(t *testing.T, ms ...maps.Map) *maps.Pool {
	t.Helper()
	b, err := json.Marshal(map[string]any{"maps": ms})
	if err != nil {
		t.Fatal(err)
	}
	p, err := maps.Load(fstest.MapFS{"maps.json": {Data: b}}, "maps.json", game.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// testPool is a small pool in the maps.json format: a plain map, one with a
// prop (x 420..540, y 210..330) and one with its own spawns.
func testPool(t *testing.T) *maps.Pool {
	t.Helper()
	return loadPool(t,
		maps.Map{ID: "open-table", Name: "Open table", Surface: "wood", Spawns: defaultSpawns, Obstacles: []maps.Obstacle{}},
		maps.Map{ID: "center-block", Name: "Center block", Surface: "tile", Spawns: defaultSpawns,
			Obstacles: []maps.Obstacle{{X: 480, Y: 270, Length: 120, Width: 120}}},
		maps.Map{ID: "offset", Name: "Offset", Surface: "wood",
			Spawns: []maps.Spawn{{ID: "P1", X: 140, Y: 400}, {ID: "P2", X: 820, Y: 140, Heading: math.Pi}}},
	)
}

func mapConfig(t *testing.T, defaultMap string) Config {
	n := 0
	return Config{
		Game: oneHitGame(), TickRate: 60, SnapshotEvery: 3,
		NewRunID: func() string { n++; return fmt.Sprintf("run-%d", n) },
		Maps:     testPool(t), DefaultMap: defaultMap, Rand: rand.New(rand.NewPCG(7, 11)),
		FirstTo: 1, // every round a whole match; match_test.go overrides it
	}
}

// mapRoom seats P1 and P2 (P2's join starts round 1) and returns the start
// message P1 received.
func mapRoom(t *testing.T, defaultMap string) (*Room, *sink, *fakeClient, *fakeClient, map[string]any) {
	t.Helper()
	s := &sink{}
	r, err := New(mapConfig(t, defaultMap), measure.NewLog(s))
	if err != nil {
		t.Fatal(err)
	}
	p1, p2 := &fakeClient{name: "p1"}, &fakeClient{name: "p2"}
	r.Join(p1)
	r.Join(p2)
	st := lastOfType(t, p1.take(t), "start")
	p2.take(t)
	return r, s, p1, p2, st
}

func startMap(t *testing.T, start map[string]any) map[string]any {
	t.Helper()
	m, ok := start["map"].(map[string]any)
	if !ok {
		t.Fatalf("start has no map: %v", start)
	}
	return m
}

// endRound finishes the current round wherever P2 spawned: a P1 shell 28
// units left of P2, moving right, hits it this tick.
func endRound(t *testing.T, r *Room, p1, p2 *fakeClient) {
	t.Helper()
	p := r.world.Tank("P2")
	r.world.AddShell("P1", p.X-28, p.Y, 320, 0)
	r.Tick()
	lastOfType(t, p1.take(t), "end")
	p2.take(t)
}

func TestStartCarriesTheDefaultMap(t *testing.T) {
	s := &sink{}
	r, err := New(mapConfig(t, "open-table"), measure.NewLog(s))
	if err != nil {
		t.Fatal(err)
	}
	p1, p2 := &fakeClient{}, &fakeClient{}
	r.Join(p1)
	if w := p1.take(t)[0]; w["nextMap"] != "open-table" {
		t.Errorf("welcome nextMap = %v, want open-table", w["nextMap"])
	}
	r.Join(p2)
	st := lastOfType(t, p2.take(t), "start")
	m := startMap(t, st)
	obs, isArray := m["obstacles"].([]any)
	if m["id"] != "open-table" || m["name"] != "Open table" || m["surface"] != "wood" || !isArray || len(obs) != 0 {
		t.Errorf("start.map = %v, want open-table with an empty obstacles array", m)
	}
}

func TestStartUsesTheMapsSpawnsAndProps(t *testing.T) {
	r, _, _, _, st := mapRoom(t, "center-block")
	m := startMap(t, st)
	obs := m["obstacles"].([]any)
	if m["id"] != "center-block" || m["surface"] != "tile" || len(obs) != 1 {
		t.Fatalf("start.map = %v", m)
	}
	o := obs[0].(map[string]any)
	if num(o, "x") != 480 || num(o, "y") != 270 || num(o, "length") != 120 || num(o, "width") != 120 || num(o, "rotation") != 0 {
		t.Errorf("obstacle = %v", o)
	}
	if len(r.world.Boxes) != 1 {
		t.Errorf("the simulation has %d props, want the map's 1", len(r.world.Boxes))
	}

	_, _, _, _, st = mapRoom(t, "offset")
	if tankX(t, st, "P1") != 140 || tankX(t, st, "P2") != 820 {
		t.Errorf("tanks not at the offset map's spawns: %v", st["tanks"])
	}
	if obs, isArray := startMap(t, st)["obstacles"].([]any); !isArray || len(obs) != 0 {
		t.Errorf("a map without props must still send an empty obstacles array, got %v", startMap(t, st)["obstacles"])
	}
}

func TestRandomMapsNeverRepeat(t *testing.T) {
	r, _, p1, p2, st := mapRoom(t, "random")
	ids := []string{startMap(t, st)["id"].(string)}
	for round := 1; round < 30; round++ {
		endRound(t, r, p1, p2)
		r.Handle(p1, []byte(fmt.Sprintf(`{"type":"restart","roundId":%d,"delayMs":0}`, round)), 0)
		st := lastOfType(t, p1.take(t), "start")
		p2.take(t)
		ids = append(ids, startMap(t, st)["id"].(string))
	}
	seen := map[string]bool{}
	for i, id := range ids {
		seen[id] = true
		if i > 0 && id == ids[i-1] {
			t.Fatalf("round %d repeated %q: %v", i+1, id, ids)
		}
	}
	if len(seen) < 3 {
		t.Errorf("30 random rounds used only %v", seen)
	}
}

// A map with random props gets a fresh layout every round, even when the host
// locks it, and the simulation's boxes are exactly the ones sent to the browsers.
func TestRandomPropsMoveEveryRound(t *testing.T) {
	cfg := mapConfig(t, "scattered-bars")
	cfg.Maps = loadPool(t, maps.Map{ID: "scattered-bars", Name: "Scattered bars", Surface: "wood",
		Spawns: defaultSpawns, Obstacles: []maps.Obstacle{},
		Random: &maps.Random{Count: 3, Shapes: []maps.Shape{{Length: 160, Width: 26}}, Turn: true}})
	r, err := New(cfg, measure.NewLog(&sink{}))
	if err != nil {
		t.Fatal(err)
	}
	p1, p2 := &fakeClient{name: "p1"}, &fakeClient{name: "p2"}
	r.Join(p1)
	r.Join(p2)
	st := lastOfType(t, p1.take(t), "start")
	p2.take(t)

	layouts := map[string]bool{}
	for round := 1; round <= 20; round++ {
		if round > 1 {
			endRound(t, r, p1, p2)
			r.Handle(p1, []byte(fmt.Sprintf(`{"type":"restart","roundId":%d,"delayMs":0}`, round-1)), 0)
			st = lastOfType(t, p1.take(t), "start")
			p2.take(t)
		}
		m := startMap(t, st)
		if m["id"] != "scattered-bars" {
			t.Fatalf("round %d: map %v, want the locked scattered-bars", round, m["id"])
		}
		obs := m["obstacles"].([]any)
		if len(obs) != 3 || len(r.world.Boxes) != 3 {
			t.Fatalf("round %d: %d obstacles sent, %d in the simulation; want 3 and 3", round, len(obs), len(r.world.Boxes))
		}
		placed := maps.Map{ID: "check", Name: "check", Surface: "wood", Spawns: defaultSpawns}
		for i, v := range obs {
			o := v.(map[string]any)
			want := game.Box{X: num(o, "x"), Y: num(o, "y"), Length: num(o, "length"), Width: num(o, "width")}
			if r.world.Boxes[i] != want {
				t.Errorf("round %d: simulation box %d = %+v, browsers got %+v", round, i, r.world.Boxes[i], want)
			}
			placed.Obstacles = append(placed.Obstacles, maps.Obstacle{X: want.X, Y: want.Y, Length: want.Length, Width: want.Width})
		}
		if err := maps.Validate(placed, game.DefaultConfig()); err != nil {
			t.Errorf("round %d: sent layout breaks the map rules: %v", round, err)
		}
		layouts[fmt.Sprint(obs)] = true
	}
	if len(layouts) < 18 {
		t.Errorf("only %d different layouts in 20 rounds", len(layouts))
	}
}

// themedPool is one map with random props and 2 power-ups per round.
func themedPool(t *testing.T) *maps.Pool {
	return loadPool(t, maps.Map{ID: "desk", Name: "Desk", Surface: "wood", Spawns: defaultSpawns,
		Obstacles: []maps.Obstacle{}, PowerUps: 2,
		Random: &maps.Random{Count: 4, Turn: true, Shapes: []maps.Shape{{Length: 170, Width: 14, Kind: "pencil"}}}})
}

func startWith(t *testing.T, cfg Config) (*Room, *fakeClient, *fakeClient, map[string]any) {
	t.Helper()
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

func TestStartSendsThemedPropsAndPickups(t *testing.T) {
	cfg := mapConfig(t, "desk")
	cfg.Maps = themedPool(t)
	r, _, _, st := startWith(t, cfg)
	obs := startMap(t, st)["obstacles"].([]any)
	if len(obs) != 4 || obs[0].(map[string]any)["kind"] != "pencil" {
		t.Errorf("start.map.obstacles = %v, want 4 pencils", obs)
	}
	pk, ok := st["pickups"].([]any)
	if !ok || len(pk) != 2 || len(r.world.Pickups) != 2 {
		t.Errorf("start.pickups = %v (simulation has %d), want 2", st["pickups"], len(r.world.Pickups))
	}
	if w, ok := st["walls"].([]any); !ok || len(w) != 0 {
		t.Errorf("start.walls = %v, want []", st["walls"])
	}
	tk := st["tanks"].([]any)[0].(map[string]any)
	if num(tk, "ammo") != 3 || tk["power"] != "" {
		t.Errorf("tank HUD fields = %v, want ammo 3 and no power", tk)
	}
}

func TestEvidenceModeHasNoPropsOrPickups(t *testing.T) {
	cfg := mapConfig(t, "desk")
	cfg.Maps = themedPool(t)
	cfg.Evidence = true
	r, _, _, st := startWith(t, cfg)
	if obs := startMap(t, st)["obstacles"].([]any); len(obs) != 0 || len(r.world.Boxes) != 0 {
		t.Errorf("evidence start.map.obstacles = %v, simulation boxes %d; want none", obs, len(r.world.Boxes))
	}
	if pk := st["pickups"].([]any); len(pk) != 0 || len(r.world.Pickups) != 0 {
		t.Errorf("evidence pickups = %v; want none", pk)
	}
}

func TestUseSendsEffectsToBothPlayers(t *testing.T) {
	r, p1, p2, _ := startWith(t, mapConfig(t, "open-table"))
	r.world.Tank("P1").Power = game.PowerMega
	r.Handle(p1, []byte(`{"type":"use","roundId":1}`), 0)
	r.Tick()
	for _, c := range []*fakeClient{p1, p2} {
		fx := lastOfType(t, c.take(t), "fx")
		if fx["kind"] != game.FXUse || fx["owner"] != "P1" || fx["power"] != game.PowerMega {
			t.Errorf("%s got fx %v, want P1 using mega", c.name, fx)
		}
	}
	if r.world.Tank("P1").Hearts != 6 {
		t.Error("use did not reach the simulation")
	}
	// A stale round's use is ignored.
	r.world.Tank("P1").Power = game.PowerSpeed
	r.Handle(p1, []byte(`{"type":"use","roundId":7}`), 0)
	if r.world.Tank("P1").Power != game.PowerSpeed {
		t.Error("use for another round was applied")
	}
}

func TestSetMap(t *testing.T) {
	tests := []struct {
		name      string
		finish    bool   // finish round 1 first (otherwise it is being played)
		alone     bool   // only P1 is in the room (waiting)
		from      string // "p1" or "p2"
		mapID     string
		wantNext  string
		wantP1    bool
		wantP2    bool
		wantError bool
	}{
		{name: "host while waiting", alone: true, from: "p1", mapID: "center-block", wantNext: "center-block", wantP1: true},
		{name: "host picks random after a round, echoed to both", finish: true, from: "p1", mapID: "random",
			wantNext: "random", wantP1: true, wantP2: true},
		{name: "unknown map is refused", finish: true, from: "p1", mapID: "lava-pit", wantNext: "open-table",
			wantP1: true, wantError: true},
		{name: "guest is refused", finish: true, from: "p2", mapID: "offset", wantNext: "open-table", wantP2: true, wantError: true},
		{name: "during play is refused", from: "p1", mapID: "offset", wantNext: "open-table", wantP1: true, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := New(mapConfig(t, "open-table"), measure.NewLog(&sink{}))
			if err != nil {
				t.Fatal(err)
			}
			p1, p2 := &fakeClient{name: "p1"}, &fakeClient{name: "p2"}
			r.Join(p1)
			if !tt.alone {
				r.Join(p2)
			}
			p1.take(t)
			p2.take(t)
			if tt.finish {
				endRound(t, r, p1, p2)
			}
			sender := map[string]*fakeClient{"p1": p1, "p2": p2}[tt.from]
			r.Handle(sender, []byte(fmt.Sprintf(`{"type":"setMap","mapId":%q}`, tt.mapID)), 0)

			if r.nextMap != tt.wantNext {
				t.Errorf("nextMap = %q, want %q", r.nextMap, tt.wantNext)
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
				if l.msg["type"] != "lobby" || l.msg["nextMap"] != tt.wantNext || l.msg["playerId"] != c.id || l.hold != 0 {
					t.Errorf("%s lobby = %v (hold %v)", c.id, l.msg, l.hold)
				}
				if _, hasMsg := l.msg["message"]; hasMsg != tt.wantError {
					t.Errorf("%s lobby message present = %v, want %v", c.id, hasMsg, tt.wantError)
				}
			}
		})
	}
}

func TestSetMapAppliesToTheNextRound(t *testing.T) {
	r, _, p1, p2, _ := mapRoom(t, "open-table")
	endRound(t, r, p1, p2)
	r.Handle(p1, []byte(`{"type":"setMap","mapId":"center-block"}`), 0)
	r.Handle(p1, []byte(`{"type":"restart","roundId":1,"delayMs":0}`), 0)
	st := lastOfType(t, p1.take(t), "start")
	p2.take(t)
	if id := startMap(t, st)["id"]; id != "center-block" {
		t.Errorf("round 2 map = %v, want center-block", id)
	}
	// The lock holds: round 3 is center-block again.
	endRound(t, r, p1, p2)
	r.Handle(p1, []byte(`{"type":"restart","roundId":2,"delayMs":0}`), 0)
	if id := startMap(t, lastOfType(t, p1.take(t), "start"))["id"]; id != "center-block" {
		t.Errorf("round 3 map = %v, want the locked center-block", id)
	}
}

func TestPropBounceIsLoggedWithTheMap(t *testing.T) {
	r, s, p1, p2, _ := mapRoom(t, "center-block")
	r.world.AddShell("P1", 414, 270, 320, 0) // the prop's left face at 1/320 s
	r.Tick()
	b := lastOfType(t, p1.take(t), "bounce")
	p2.take(t)
	if num(b, "x") != 415 || num(b, "vx") != -320 {
		t.Fatalf("bounce = %v, want the prop's face at x=415", b)
	}
	ack := []byte(fmt.Sprintf(`{"type":"bounceDrawn","runId":"run-1","roundId":1,"bounceId":%v}`, b["bounceId"]))
	r.Handle(p1, ack, 1)
	r.Handle(p2, ack, 2)
	if len(s.rows) != 1 || s.rows[0].MapID != "center-block" || s.rows[0].Status() != "complete" {
		t.Errorf("rows = %+v, want one complete row on center-block", s.rows)
	}
}

func TestNewRejectsBadMapConfig(t *testing.T) {
	tests := []struct {
		name       string
		pool       bool
		defaultMap string
		wantErr    string
	}{
		{"pool with a known default", true, "open-table", ""},
		{"pool with random", true, "random", ""},
		{"pool without a default", true, "", "DefaultMap"},
		{"unknown default", true, "lava-pit", "lava-pit"},
		{"default without a pool", false, "open-table", "map pool"},
		{"no pool, no default", false, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := mapConfig(t, tt.defaultMap)
			if !tt.pool {
				cfg.Maps = nil
			}
			_, err := New(cfg, measure.NewLog(&sink{}))
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("New() = %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("New() error = %v, want one mentioning %q", err, tt.wantErr)
			}
		})
	}
}

func TestWithoutAPoolNoMapIsSent(t *testing.T) {
	r, _ := newRoom(nil)
	p1, p2 := &fakeClient{}, &fakeClient{}
	r.Join(p1)
	r.Join(p2)
	msgs := p1.take(t)
	if _, ok := msgs[0]["nextMap"]; ok {
		t.Errorf("welcome has nextMap without a pool: %v", msgs[0])
	}
	if _, ok := lastOfType(t, msgs, "start")["map"]; ok {
		t.Error("start has a map without a pool")
	}
	p2.take(t)
	r.Handle(p1, []byte(`{"type":"setMap","mapId":"open-table"}`), 0)
	if l := p1.take(t); len(l) != 1 || l[0]["message"] == nil {
		t.Errorf("setMap without a pool got %v, want a refusal", l)
	}
}
