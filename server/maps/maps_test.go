package maps

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"testing/fstest"

	"bankshot/server/game"
)

var cfg = game.DefaultConfig() // 960 x 540, tank radius 18

func validMap(id string) Map {
	return Map{
		ID: id, Name: "Map " + id, Surface: "wood",
		Spawns:    []Spawn{{ID: "P1", X: 160, Y: 270}, {ID: "P2", X: 800, Y: 270, Heading: math.Pi}},
		Obstacles: []Obstacle{{X: 480, Y: 270, Length: 120, Width: 120}}, // x 420..540, y 210..330
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		edit    func(*Map)
		wantErr string // "" = valid
	}{
		{"valid", func(*Map) {}, ""},
		{"no props", func(m *Map) { m.Obstacles = nil }, ""},
		{"a prop flush against a wall", func(m *Map) { m.Obstacles = []Obstacle{{X: 50, Y: 100, Length: 100, Width: 60}} }, ""},
		{"empty id", func(m *Map) { m.ID = "" }, "id"},
		{"empty name", func(m *Map) { m.Name = "" }, "name"},
		{"unknown surface", func(m *Map) { m.Surface = "lava" }, "surface"},
		{"rotated prop", func(m *Map) { m.Obstacles[0].Rotation = 0.3 }, "rotation"},
		{"zero-size prop", func(m *Map) { m.Obstacles[0].Width = 0 }, "size"},
		{"prop outside the arena", func(m *Map) { m.Obstacles[0].X = 940 }, "outside the arena"},
		// x0 = 20: a 20-unit gap to the left wall; a tank needs 2·18 + 10 = 46.
		{"gap to a wall too narrow", func(m *Map) { m.Obstacles = []Obstacle{{X: 70, Y: 100, Length: 100, Width: 60}} }, "gap to a wall"},
		{"props too close together", func(m *Map) {
			m.Obstacles = append(m.Obstacles, Obstacle{X: 480, Y: 380, Length: 60, Width: 40}) // 30 below the block
		}, "apart"},
		// P1's edge is 420 - 380 - 18 = 22 from the block; spawns need 30.
		{"spawn too close to a prop", func(m *Map) { m.Spawns[0].X = 380 }, "spawn"},
		{"spawn outside the arena", func(m *Map) { m.Spawns[0].X = 10 }, "outside the arena"},
		{"spawns overlap", func(m *Map) { m.Spawns[1].X, m.Spawns[1].Y = 170, 280 }, "overlap"},
		{"missing P2", func(m *Map) { m.Spawns = m.Spawns[:1] }, "one P1 and one P2"},
		{"two P1 spawns", func(m *Map) { m.Spawns[1].ID = "P1" }, "one P1 and one P2"},
		{"a third spawn", func(m *Map) { m.Spawns = append(m.Spawns, Spawn{ID: "P3", X: 480, Y: 60}) }, "one P1 and one P2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := validMap("a")
			tt.edit(&m)
			err := Validate(m, cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("Validate() = %v, want an error mentioning %q", err, tt.wantErr)
			}
		})
	}
}

func poolFS(t *testing.T, maps ...Map) fstest.MapFS {
	t.Helper()
	b, err := json.Marshal(map[string]any{"comment": "test pool", "maps": maps})
	if err != nil {
		t.Fatal(err)
	}
	return fstest.MapFS{"maps.json": {Data: b}}
}

func TestLoad(t *testing.T) {
	p, err := Load(poolFS(t, validMap("a"), validMap("b")), "maps.json", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if ms := p.Maps(); len(ms) != 2 || ms[0].ID != "a" || ms[1].ID != "b" {
		t.Errorf("Maps() = %+v", ms)
	}
	if m, ok := p.ByID("b"); !ok || m.Name != "Map b" {
		t.Errorf("ByID(b) = %+v, %v", m, ok)
	}
	if _, ok := p.ByID("nope"); ok {
		t.Error("ByID(nope) found a map")
	}
	ms := p.Maps()
	ms[0].ID = "changed"
	if p.Maps()[0].ID != "a" {
		t.Error("Maps() exposes the pool's own slice")
	}
}

func TestLoadRejects(t *testing.T) {
	bad := validMap("broken")
	bad.Spawns = nil
	worse := validMap("worse")
	worse.Surface = ""
	tests := []struct {
		name    string
		fsys    fstest.MapFS
		wantErr []string
	}{
		{"missing file", fstest.MapFS{}, []string{"maps.json"}},
		{"not JSON", fstest.MapFS{"maps.json": {Data: []byte("{maps:")}}, []string{"maps.json"}},
		{"empty pool", poolFS(t), []string{"no maps"}},
		{"duplicate ids", poolFS(t, validMap("a"), validMap("a")), []string{"duplicate", `"a"`}},
		{"every bad map is reported", poolFS(t, bad, validMap("ok"), worse), []string{`"broken"`, `"worse"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(tt.fsys, "maps.json", cfg)
			if err == nil {
				t.Fatal("Load succeeded")
			}
			for _, w := range tt.wantErr {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not mention %q", err, w)
				}
			}
		})
	}
}

func TestPickNeverRepeatsAndCoversThePool(t *testing.T) {
	p, err := Load(poolFS(t, validMap("a"), validMap("b"), validMap("c")), "maps.json", cfg)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	counts := map[string]int{}
	last := ""
	for i := 0; i < 3000; i++ {
		m := p.Pick(rng, last)
		if m.ID == last {
			t.Fatalf("pick %d repeated %q", i, last)
		}
		counts[m.ID]++
		last = m.ID
	}
	for _, id := range []string{"a", "b", "c"} {
		if counts[id] < 800 { // ~1000 each when uniform
			t.Errorf("map %q picked %d times out of 3000: %v", id, counts[id], counts)
		}
	}
}

func TestPickFromOneMapPool(t *testing.T) {
	p, err := Load(poolFS(t, validMap("only")), "maps.json", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if m := p.Pick(rand.New(rand.NewPCG(1, 2)), "only"); m.ID != "only" {
		t.Errorf("Pick = %q, want the only map even if it was last", m.ID)
	}
}

// randomMap has no fixed props and count random boxes of shape s per round.
func randomMap(id string, count int, s Shape, turn bool) Map {
	m := validMap(id)
	m.Obstacles = nil
	m.Random = &Random{Count: count, Shapes: []Shape{s}, Turn: turn}
	return m
}

func TestPlaceFollowsTheRulesEveryRound(t *testing.T) {
	tests := []Map{
		randomMap("blocks", 4, Shape{Length: 60, Width: 60}, false),
		randomMap("bars", 3, Shape{Length: 160, Width: 26}, true),
		func() Map { // a fixed prop plus random ones around it
			m := validMap("mixed")
			m.Random = &Random{Count: 2, Shapes: []Shape{{Length: 60, Width: 60}, {Length: 120, Width: 26}}, Turn: true}
			return m
		}(),
	}
	for _, m := range tests {
		t.Run(m.ID, func(t *testing.T) {
			want := len(m.Obstacles) + m.Random.Count
			layouts := map[string]bool{}
			for seed := uint64(0); seed < 2000; seed++ {
				got, err := m.Place(rand.New(rand.NewPCG(seed, 3)), cfg)
				if err != nil {
					t.Fatalf("seed %d: %v", seed, err)
				}
				if len(got.Obstacles) != want || got.Random != nil {
					t.Fatalf("seed %d: %d obstacles (random %v), want %d placed", seed, len(got.Obstacles), got.Random, want)
				}
				if err := Validate(got, cfg); err != nil {
					t.Fatalf("seed %d: placed layout breaks the rules: %v\n%+v", seed, err, got.Obstacles)
				}
				for i, o := range got.Obstacles {
					if i < len(m.Obstacles) && o != m.Obstacles[i] {
						t.Fatalf("seed %d: fixed prop %d moved: %+v", seed, i, o)
					}
					if o.X != math.Round(o.X) || o.Y != math.Round(o.Y) {
						t.Fatalf("seed %d: prop %+v is not on whole units", seed, o)
					}
				}
				b, _ := json.Marshal(got.Obstacles)
				layouts[string(b)] = true
			}
			// Random means random: nearly every round should look different.
			if len(layouts) < 1900 {
				t.Errorf("only %d distinct layouts in 2000 rounds", len(layouts))
			}
		})
	}
}

func TestPlaceTurnsBarsBothWays(t *testing.T) {
	count := func(turn bool) (horizontal, vertical int) {
		m := randomMap("bars", 3, Shape{Length: 160, Width: 26}, turn)
		for seed := uint64(0); seed < 300; seed++ {
			got, err := m.Place(rand.New(rand.NewPCG(seed, 5)), cfg)
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range got.Obstacles {
				if o.Length > o.Width {
					horizontal++
				} else {
					vertical++
				}
			}
		}
		return
	}
	if h, v := count(true); h == 0 || v == 0 {
		t.Errorf("turn: %d horizontal, %d vertical bars; want both", h, v)
	}
	if _, v := count(false); v != 0 {
		t.Errorf("no turn: %d vertical bars, want 0", v)
	}
}

func TestPlaceWithoutRandomKeepsTheMap(t *testing.T) {
	m := validMap("fixed")
	got, err := m.Place(rand.New(rand.NewPCG(1, 2)), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Obstacles) != 1 || got.Obstacles[0] != m.Obstacles[0] {
		t.Errorf("Place changed a map without random props: %+v", got.Obstacles)
	}
	got.Obstacles[0].X = 1
	if m.Obstacles[0].X != 480 {
		t.Error("Place returned the definition's own slice")
	}
}

func TestPlaceIsReproducible(t *testing.T) {
	m := randomMap("blocks", 4, Shape{Length: 60, Width: 60}, false)
	a, _ := m.Place(rand.New(rand.NewPCG(42, 1)), cfg)
	b, _ := m.Place(rand.New(rand.NewPCG(42, 1)), cfg)
	if fmt.Sprint(a.Obstacles) != fmt.Sprint(b.Obstacles) {
		t.Errorf("same seed, different layouts:\n%+v\n%+v", a.Obstacles, b.Obstacles)
	}
}

func TestValidateRandom(t *testing.T) {
	tests := []struct {
		name    string
		random  Random
		wantErr string // "" = valid
	}{
		{"valid", Random{Count: 3, Shapes: []Shape{{Length: 160, Width: 26}}, Turn: true}, ""},
		{"zero count", Random{}, ""},
		{"negative count", Random{Count: -1, Shapes: []Shape{{Length: 60, Width: 60}}}, "count"},
		{"count without shapes", Random{Count: 2}, "shape"},
		{"zero-size shape", Random{Count: 1, Shapes: []Shape{{Length: 0, Width: 60}}}, "shape"},
		{"too many to fit", Random{Count: 60, Shapes: []Shape{{Length: 120, Width: 120}}}, "random"},
		{"too big for the arena", Random{Count: 1, Shapes: []Shape{{Length: 2000, Width: 30}}}, "random"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := validMap("r")
			m.Obstacles = nil
			r := tt.random
			m.Random = &r
			err := Validate(m, cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("Validate() = %v, want an error mentioning %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadKeepsRandomRules(t *testing.T) {
	p, err := Load(poolFS(t, randomMap("bars", 3, Shape{Length: 160, Width: 26}, true)), "maps.json", cfg)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := p.ByID("bars")
	if m.Random == nil || m.Random.Count != 3 || !m.Random.Turn || m.Random.Shapes[0] != (Shape{Length: 160, Width: 26}) {
		t.Errorf("loaded random = %+v", m.Random)
	}
}

// Holden, Dec 2: themed props and 2 power-ups per map, per round.
func TestPlaceThemedPropsAndPickups(t *testing.T) {
	m := validMap("desk")
	m.Obstacles = nil
	m.Random = &Random{Count: 5, Turn: true, Shapes: []Shape{
		{Length: 170, Width: 14, Kind: "pencil"}, {Length: 44, Width: 26, Kind: "eraser"},
		{Length: 110, Width: 80, Kind: "book"}}}
	m.PowerUps = 2
	if err := Validate(m, cfg); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	powers := map[string]bool{}
	for seed := uint64(0); seed < 500; seed++ {
		got, err := m.Place(rand.New(rand.NewPCG(seed, 7)), cfg)
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		for _, o := range got.Obstacles {
			if o.Kind == "" {
				t.Fatalf("seed %d: prop %+v lost its kind", seed, o)
			}
			kinds[o.Kind] = true
		}
		if len(got.Pickups) != 2 {
			t.Fatalf("seed %d: %d pickups, want 2", seed, len(got.Pickups))
		}
		a, b := got.Pickups[0], got.Pickups[1]
		if math.Hypot(a.X-b.X, a.Y-b.Y) < pickupApart {
			t.Fatalf("seed %d: pickups %+v and %+v too close", seed, a, b)
		}
		for _, p := range got.Pickups {
			powers[p.Kind] = true
			for _, s := range m.Spawns {
				if math.Hypot(s.X-p.X, s.Y-p.Y) < pickupSpawnClear {
					t.Fatalf("seed %d: pickup %+v on top of spawn %s", seed, p, s.ID)
				}
			}
			for _, o := range got.Obstacles {
				if gap(o.rect(), rect{p.X, p.X, p.Y, p.Y}) < cfg.TankRadius+pickupWallGap {
					t.Fatalf("seed %d: pickup %+v can't be reached next to %+v", seed, p, o)
				}
			}
		}
		if l := got.Layout(); len(l.Pickups) != 2 {
			t.Fatalf("Layout lost the pickups: %+v", l.Pickups)
		}
	}
	if len(kinds) != 3 {
		t.Errorf("prop kinds used: %v, want all 3", kinds)
	}
	if len(powers) != len(game.Powers) {
		t.Errorf("power-ups seen in 1000 pickups: %v, want all %d kinds", powers, len(game.Powers))
	}
}

func TestValidatePowerUps(t *testing.T) {
	for _, n := range []int{-1, maxPowerUps + 1} {
		m := validMap("p")
		m.PowerUps = n
		if err := Validate(m, cfg); err == nil || !strings.Contains(err.Error(), "powerUps") {
			t.Errorf("powerUps %d: Validate() = %v, want a powerUps error", n, err)
		}
	}
}

func TestLayout(t *testing.T) {
	l := validMap("a").Layout()
	if len(l.Spawns) != 2 || l.Spawns[1] != (game.Spawn{ID: "P2", X: 800, Y: 270, Heading: math.Pi}) {
		t.Errorf("spawns = %+v", l.Spawns)
	}
	if len(l.Boxes) != 1 || l.Boxes[0] != (game.Box{X: 480, Y: 270, Length: 120, Width: 120}) {
		t.Errorf("boxes = %+v", l.Boxes)
	}
}
