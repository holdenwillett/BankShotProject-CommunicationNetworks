package maps

import (
	"encoding/json"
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

func TestLayout(t *testing.T) {
	l := validMap("a").Layout()
	if len(l.Spawns) != 2 || l.Spawns[1] != (game.Spawn{ID: "P2", X: 800, Y: 270, Heading: math.Pi}) {
		t.Errorf("spawns = %+v", l.Spawns)
	}
	if len(l.Boxes) != 1 || l.Boxes[0] != (game.Box{X: 480, Y: 270, Length: 120, Width: 120}) {
		t.Errorf("boxes = %+v", l.Boxes)
	}
}
