// Package maps loads the map pool in public/maps.json (Holden's layouts,
// docs/PROTOCOL.md), checks that every map is playable geometry, and picks a
// map for each round. The server reads the same file the browser draws from,
// so prop edges agree on both sides.
package maps

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"math/rand/v2"
	"slices"

	"bankshot/server/game"
)

// Surfaces the client can draw.
var Surfaces = []string{"wood", "tile", "rug"}

// Spawn is a tank's starting place. Heading is radians, 0 = facing +x.
type Spawn struct {
	ID      string  `json:"id"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Heading float64 `json:"heading"`
}

// Obstacle is a solid box centered at X, Y: Length along its rotation and
// Width across it. The pool uses rotation 0 only (axis-aligned).
type Obstacle struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Length   float64 `json:"length"`
	Width    float64 `json:"width"`
	Rotation float64 `json:"rotation"`
}

// Map is one layout from the pool.
type Map struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Surface   string     `json:"surface"`
	Spawns    []Spawn    `json:"spawns"`
	Obstacles []Obstacle `json:"obstacles"`
}

// Layout is the map's geometry for the simulation.
func (m Map) Layout() game.Layout {
	l := game.Layout{
		Spawns: make([]game.Spawn, 0, len(m.Spawns)),
		Boxes:  make([]game.Box, 0, len(m.Obstacles)),
	}
	for _, s := range m.Spawns {
		l.Spawns = append(l.Spawns, game.Spawn{ID: s.ID, X: s.X, Y: s.Y, Heading: s.Heading})
	}
	for _, o := range m.Obstacles {
		l.Boxes = append(l.Boxes, game.Box{X: o.X, Y: o.Y, Length: o.Length, Width: o.Width})
	}
	return l
}

// Geometry rules (Holden's maps_test.go, now enforced at server start).
const (
	passMargin = 10.0 // a gap must be a tank's diameter plus this
	spawnClear = 30.0 // free space between a spawned tank's edge and any prop
)

// Pool is a validated set of maps. Use Load.
type Pool struct {
	maps []Map
}

// Load reads and validates the pool file name in fsys, against the game's
// arena and tank sizes. Every problem found is reported.
func Load(fsys fs.FS, name string, cfg game.Config) (*Pool, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, fmt.Errorf("map pool: %w", err)
	}
	var file struct {
		Maps []Map `json:"maps"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("map pool %s: %w", name, err)
	}
	if len(file.Maps) == 0 {
		return nil, fmt.Errorf("map pool %s: no maps", name)
	}
	var errs []error
	seen := map[string]bool{}
	for _, m := range file.Maps {
		if seen[m.ID] {
			errs = append(errs, fmt.Errorf("duplicate map id %q", m.ID))
		}
		seen[m.ID] = true
		if err := Validate(m, cfg); err != nil {
			errs = append(errs, fmt.Errorf("map %q: %w", m.ID, err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("map pool %s:\n%w", name, err)
	}
	return &Pool{maps: file.Maps}, nil
}

// rect is an axis-aligned box: x0..x1, y0..y1.
type rect struct{ x0, x1, y0, y1 float64 }

func (o Obstacle) rect() rect {
	return rect{o.X - o.Length/2, o.X + o.Length/2, o.Y - o.Width/2, o.Y + o.Width/2}
}

// gap is the clear distance between two rects (0 when they touch or overlap).
func gap(a, b rect) float64 {
	dx := math.Max(0, math.Max(a.x0, b.x0)-math.Min(a.x1, b.x1))
	dy := math.Max(0, math.Max(a.y0, b.y0)-math.Min(a.y1, b.y1))
	return math.Hypot(dx, dy)
}

// Validate checks one map's geometry: axis-aligned props inside the arena,
// every gap wide enough for a tank, and one clear P1 and P2 spawn.
func Validate(m Map, cfg game.Config) error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if m.ID == "" {
		bad("needs an id")
	}
	if m.Name == "" {
		bad("needs a name")
	}
	if !slices.Contains(Surfaces, m.Surface) {
		bad("surface %q is not one of %v", m.Surface, Surfaces)
	}

	R := cfg.TankRadius
	pass := 2*R + passMargin
	arena := rect{0, cfg.Width, 0, cfg.Height}
	var boxes []rect
	for i, o := range m.Obstacles {
		if o.Rotation != 0 {
			bad("obstacle %d: rotation %v; only axis-aligned props are supported", i, o.Rotation)
		}
		if o.Length <= 0 || o.Width <= 0 {
			bad("obstacle %d: size %v x %v", i, o.Length, o.Width)
			continue
		}
		b := o.rect()
		if b.x0 < arena.x0 || b.y0 < arena.y0 || b.x1 > arena.x1 || b.y1 > arena.y1 {
			bad("obstacle %d is outside the arena: x %v..%v, y %v..%v", i, b.x0, b.x1, b.y0, b.y1)
		}
		for _, g := range []float64{b.x0, b.y0, arena.x1 - b.x1, arena.y1 - b.y1} {
			if g > 0 && g < pass {
				bad("obstacle %d leaves a %.0f-unit gap to a wall; a tank needs %.0f", i, g, pass)
			}
		}
		for j, other := range boxes {
			if g := gap(other, b); g < pass {
				bad("obstacles %d and %d are %.0f apart; a tank needs %.0f", j, i, g, pass)
			}
		}
		boxes = append(boxes, b)
	}

	count := map[string]int{}
	for _, s := range m.Spawns {
		count[s.ID]++
		if s.X < R || s.Y < R || s.X > cfg.Width-R || s.Y > cfg.Height-R {
			bad("%s spawn (%v, %v) is outside the arena", s.ID, s.X, s.Y)
		}
		for i, b := range boxes {
			if d := gap(b, rect{s.X, s.X, s.Y, s.Y}) - R; d < spawnClear {
				bad("%s spawn is %.0f from obstacle %d; it needs %.0f", s.ID, d, i, spawnClear)
			}
		}
	}
	if len(m.Spawns) != 2 || count["P1"] != 1 || count["P2"] != 1 {
		bad("needs exactly one P1 and one P2 spawn, has %d spawns", len(m.Spawns))
	} else if a, b := m.Spawns[0], m.Spawns[1]; math.Hypot(a.X-b.X, a.Y-b.Y) < 2*R {
		bad("the P1 and P2 spawns overlap")
	}
	return errors.Join(errs...)
}

// Maps returns the pool in file order.
func (p *Pool) Maps() []Map { return slices.Clone(p.maps) }

// ByID returns the map with id.
func (p *Pool) ByID(id string) (Map, bool) {
	for _, m := range p.maps {
		if m.ID == id {
			return m, true
		}
	}
	return Map{}, false
}

// Pick returns a map chosen uniformly at random, never lastID again when the
// pool has another map.
func (p *Pool) Pick(rng *rand.Rand, lastID string) Map {
	choices := p.maps
	if len(p.maps) > 1 {
		choices = slices.DeleteFunc(slices.Clone(p.maps), func(m Map) bool { return m.ID == lastID })
	}
	return choices[rng.IntN(len(choices))]
}
