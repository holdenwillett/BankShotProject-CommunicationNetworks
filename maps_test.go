package main

// Checks the map pool in public/maps.json (Holden's layouts, docs/PROTOCOL.md):
// five maps, each with clear spawns and room for a tank to get around every
// prop. It reads the copy embedded in the binary, the same one the server
// would select from. It checks spacing only, not whether a map plays well
// (Process Log A17).

import (
	"encoding/json"
	"io/fs"
	"math"
	"testing"

	"bankshot/server/game"
)

type mapFile struct {
	Maps []mapDef `json:"maps"`
}

type mapDef struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Surface   string     `json:"surface"`
	Spawns    []mapSpawn `json:"spawns"`
	Obstacles []mapBox   `json:"obstacles"`
}

type mapSpawn struct {
	ID      string  `json:"id"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Heading float64 `json:"heading"`
}

type mapBox struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Length   float64 `json:"length"`
	Width    float64 `json:"width"`
	Rotation float64 `json:"rotation"`
}

// rect is an axis-aligned box: x0..x1, y0..y1.
type rect struct{ x0, x1, y0, y1 float64 }

func (b mapBox) rect() rect {
	return rect{b.X - b.Length/2, b.X + b.Length/2, b.Y - b.Width/2, b.Y + b.Width/2}
}

// gap is the clear distance between two rects (0 when they touch or overlap).
func gap(a, b rect) float64 {
	dx := math.Max(0, math.Max(a.x0, b.x0)-math.Min(a.x1, b.x1))
	dy := math.Max(0, math.Max(a.y0, b.y0)-math.Min(a.y1, b.y1))
	return math.Hypot(dx, dy)
}

func loadMaps(t *testing.T) []mapDef {
	t.Helper()
	static, err := staticFS("")
	if err != nil {
		t.Fatal(err)
	}
	data, err := fs.ReadFile(static, "maps.json")
	if err != nil {
		t.Fatalf("embedded client missing maps.json: %v", err)
	}
	var f mapFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("maps.json: %v", err)
	}
	return f.Maps
}

func TestMapPool(t *testing.T) {
	maps := loadMaps(t)
	if len(maps) != 5 {
		t.Fatalf("map pool has %d maps, want 5", len(maps))
	}
	seen := map[string]bool{}
	for _, m := range maps {
		if m.ID == "" || m.Name == "" {
			t.Errorf("map %+v needs an id and a name", m)
		}
		if seen[m.ID] {
			t.Errorf("duplicate map id %q", m.ID)
		}
		seen[m.ID] = true
		if m.Surface != "wood" && m.Surface != "tile" {
			t.Errorf("%s: surface %q, want wood or tile (Holden, Dec 2)", m.ID, m.Surface)
		}
	}
}

func TestMapGeometry(t *testing.T) {
	cfg := game.DefaultConfig()
	arena := rect{0, cfg.Width, 0, cfg.Height}
	pass := 2*cfg.TankRadius + 10 // a tank needs this much room to get through a gap
	const spawnClear = 30.0       // free space around a spawned tank's edge

	for _, m := range loadMaps(t) {
		t.Run(m.ID, func(t *testing.T) {
			var boxes []rect
			for i, o := range m.Obstacles {
				if o.Rotation != 0 {
					t.Errorf("obstacle %d: rotation %v; the pool uses axis-aligned boxes only", i, o.Rotation)
				}
				if o.Length <= 0 || o.Width <= 0 {
					t.Errorf("obstacle %d: size %vx%v", i, o.Length, o.Width)
				}
				b := o.rect()
				if b.x0 < arena.x0 || b.y0 < arena.y0 || b.x1 > arena.x1 || b.y1 > arena.y1 {
					t.Errorf("obstacle %d sticks out of the arena: %+v", i, b)
				}
				// A gap to a wall must be either closed or wide enough for a tank.
				for _, g := range []float64{b.x0, b.y0, arena.x1 - b.x1, arena.y1 - b.y1} {
					if g > 0 && g < pass {
						t.Errorf("obstacle %d leaves a %.0f-unit gap to a wall; a tank needs %.0f", i, g, pass)
					}
				}
				boxes = append(boxes, b)
			}
			for i := range boxes {
				for j := i + 1; j < len(boxes); j++ {
					if g := gap(boxes[i], boxes[j]); g < pass {
						t.Errorf("obstacles %d and %d are %.0f apart; a tank needs %.0f", i, j, g, pass)
					}
				}
			}

			ids := map[string]bool{}
			for _, s := range m.Spawns {
				ids[s.ID] = true
				r := cfg.TankRadius
				if s.X < r || s.Y < r || s.X > cfg.Width-r || s.Y > cfg.Height-r {
					t.Errorf("%s spawn (%v,%v) is outside the arena", s.ID, s.X, s.Y)
				}
				for i, b := range boxes {
					if d := gap(b, rect{s.X, s.X, s.Y, s.Y}) - r; d < spawnClear {
						t.Errorf("%s spawn is %.0f from obstacle %d; want at least %.0f", s.ID, d, i, spawnClear)
					}
				}
			}
			if len(m.Spawns) != 2 || !ids["P1"] || !ids["P2"] {
				t.Errorf("spawns %+v, want one P1 and one P2", m.Spawns)
			}
		})
	}
}
