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

// Surfaces the client can draw (Holden chose wood and tile, Dec 2).
var Surfaces = []string{"wood", "tile"}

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
	Kind     string  `json:"kind,omitempty"` // what the client draws: pencil, book, dice, ...
}

// Shape is the size of a random prop before any turn, and what it looks like.
type Shape struct {
	Length float64 `json:"length"`
	Width  float64 `json:"width"`
	Kind   string  `json:"kind,omitempty"`
}

// Random adds Count props at new random positions every round (Holden,
// Dec 2). Each takes a random shape from Shapes; with Turn it may also be
// placed a quarter turn round (length and width swapped). Place lays them out.
type Random struct {
	Count  int     `json:"count"`
	Shapes []Shape `json:"shapes"`
	Turn   bool    `json:"turn"`
}

// Map is one layout from the pool. Obstacles are fixed every round; Random,
// if set, adds props that move each round (see Place).
type Map struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Surface   string     `json:"surface"`
	Spawns    []Spawn    `json:"spawns"`
	Obstacles []Obstacle `json:"obstacles"`
	Random    *Random    `json:"random,omitempty"`
	// PowerUps is how many pickups Place scatters each round (Holden, Dec 2: 2).
	PowerUps int `json:"powerUps,omitempty"`
	// Pickups is one round's power-ups, filled in by Place.
	Pickups []game.Pickup `json:"-"`
}

// Layout is the map's geometry for the simulation.
func (m Map) Layout() game.Layout {
	l := game.Layout{
		Spawns:  make([]game.Spawn, 0, len(m.Spawns)),
		Boxes:   make([]game.Box, 0, len(m.Obstacles)),
		Pickups: slices.Clone(m.Pickups),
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
	if r := m.Random; r != nil {
		switch {
		case r.Count < 0:
			bad("random count %d is negative", r.Count)
		case r.Count > 0 && len(r.Shapes) == 0:
			bad("random count %d needs at least one shape", r.Count)
		}
		for i, s := range r.Shapes {
			if s.Length <= 0 || s.Width <= 0 {
				bad("random shape %d: size %v x %v", i, s.Length, s.Width)
			}
		}
	}
	if m.PowerUps < 0 || m.PowerUps > maxPowerUps {
		bad("powerUps %d is not between 0 and %d", m.PowerUps, maxPowerUps)
	}
	// Prove the random props and pickups always fit, so a round can never
	// fail to start: lay out feasibilityRounds rounds with fixed seeds.
	if len(errs) == 0 && ((m.Random != nil && m.Random.Count > 0) || m.PowerUps > 0) {
		for seed := uint64(0); seed < feasibilityRounds; seed++ {
			if _, err := m.Place(rand.New(rand.NewPCG(seed, feasibilitySeed)), cfg); err != nil {
				bad("random props: %v", err)
				break
			}
		}
	}
	return errors.Join(errs...)
}

// Pickup placement rules: reachable (a tank fits around it), not on a spawn,
// and spread out.
const (
	maxPowerUps       = 4
	pickupWallGap     = 10.0  // extra room beyond a tank radius from walls and props
	pickupSpawnClear  = 100.0 // from either spawn
	pickupApart       = 120.0 // between pickups
	pickupTriesPerOne = 300
)

// How Validate proves a map's random props always fit.
const (
	feasibilityRounds = 200
	feasibilitySeed   = 0x5eed
)

// Retry limits for placing random props. With the shipped pool a layout
// almost always succeeds on its first attempt; the limits only stop an
// impossible map from looping forever.
const (
	layoutTries = 100
	propTries   = 200
)

// Place lays out one round of m: its fixed obstacles plus Random.Count props
// at new random positions, on whole units, following every rule Validate
// checks (tank-sized gaps to walls and to every other prop, and clear spawns).
// The result has Random cleared, so it can go straight to Layout and to the
// browsers. A map without random props is returned with a copy of its
// obstacles. The error means m's random props cannot fit; Validate rejects
// such a map at load, so the server never sees it.
func (m Map) Place(rng *rand.Rand, cfg game.Config) (Map, error) {
	out := m
	out.Random = nil
	out.Pickups = nil
	out.Obstacles = slices.Clone(m.Obstacles)
	if out.Obstacles == nil {
		out.Obstacles = []Obstacle{}
	}
	if m.Random != nil && m.Random.Count > 0 {
		props, err := m.placeProps(rng, cfg, out.Obstacles)
		if err != nil {
			return Map{}, err
		}
		out.Obstacles = props
	}
	if m.PowerUps > 0 {
		pickups, err := placePickups(rng, cfg, m.PowerUps, out.Obstacles, m.Spawns)
		if err != nil {
			return Map{}, err
		}
		out.Pickups = pickups
	}
	return out, nil
}

// placePickups scatters n power-ups of random kinds where a tank can reach
// them, away from the spawns and from each other.
func placePickups(rng *rand.Rand, cfg game.Config, n int, props []Obstacle, spawns []Spawn) ([]game.Pickup, error) {
	R := cfg.TankRadius
	edge := R + pickupWallGap
	var out []game.Pickup
	for i := 0; i < n; i++ {
		placed := false
		for try := 0; try < pickupTriesPerOne && !placed; try++ {
			x, okX := randomCenter(rng, 0, cfg.Width, edge)
			y, okY := randomCenter(rng, 0, cfg.Height, edge)
			if !okX || !okY {
				return nil, fmt.Errorf("no room for pickups in the arena")
			}
			at := rect{x, x, y, y}
			ok := true
			for _, o := range props {
				if gap(o.rect(), at) < edge {
					ok = false
				}
			}
			for _, s := range spawns {
				if math.Hypot(s.X-x, s.Y-y) < pickupSpawnClear {
					ok = false
				}
			}
			for _, p := range out {
				if math.Hypot(p.X-x, p.Y-y) < pickupApart {
					ok = false
				}
			}
			if ok {
				out = append(out, game.Pickup{Kind: game.Powers[rng.IntN(len(game.Powers))], X: x, Y: y})
				placed = true
			}
		}
		if !placed {
			return nil, fmt.Errorf("could not place %d pickups", n)
		}
	}
	return out, nil
}

// placeProps adds Random.Count props to fixed under Validate's rules.
func (m Map) placeProps(rng *rand.Rand, cfg game.Config, fixed []Obstacle) ([]Obstacle, error) {
	R := cfg.TankRadius
	pass := 2*R + passMargin
	for attempt := 0; attempt < layoutTries; attempt++ {
		props := slices.Clone(fixed)
		for i := 0; i < m.Random.Count && props != nil; i++ {
			placed := false
			for try := 0; try < propTries && !placed; try++ {
				s := m.Random.Shapes[rng.IntN(len(m.Random.Shapes))]
				length, width := s.Length, s.Width
				if m.Random.Turn && rng.IntN(2) == 1 {
					length, width = width, length
				}
				x, okX := randomCenter(rng, length, cfg.Width, pass)
				y, okY := randomCenter(rng, width, cfg.Height, pass)
				if !okX || !okY {
					return nil, fmt.Errorf("a %v x %v prop does not fit in the arena", length, width)
				}
				o := Obstacle{X: x, Y: y, Length: length, Width: width, Kind: s.Kind}
				if fits(o, props, m.Spawns, R, pass) {
					props = append(props, o)
					placed = true
				}
			}
			if !placed {
				props = nil
			}
		}
		if props != nil {
			return props, nil
		}
	}
	return nil, fmt.Errorf("could not place %d props in %d tries", m.Random.Count, layoutTries)
}

// randomCenter picks a whole-unit center so a prop of this size keeps at
// least pass to both walls along one axis.
func randomCenter(rng *rand.Rand, size, span, pass float64) (float64, bool) {
	lo := math.Ceil(pass + size/2)
	hi := math.Floor(span - pass - size/2)
	if hi < lo {
		return 0, false
	}
	return lo + float64(rng.IntN(int(hi-lo)+1)), true
}

// fits reports whether o can join props under Validate's rules. Wall gaps are
// already guaranteed by randomCenter.
func fits(o Obstacle, props []Obstacle, spawns []Spawn, R, pass float64) bool {
	b := o.rect()
	for _, p := range props {
		if gap(p.rect(), b) < pass {
			return false
		}
	}
	for _, s := range spawns {
		if gap(b, rect{s.X, s.X, s.Y, s.Y})-R < spawnClear {
			return false
		}
	}
	return true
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
