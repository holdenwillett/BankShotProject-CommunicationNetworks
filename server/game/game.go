// Package game is the authoritative Bankshot simulation. It has no I/O: the
// room calls Step at a fixed rate and turns the returned events into messages.
//
// Time is simulation time (seconds of Step), never wall-clock time, so a test
// run is fully deterministic.
package game

import (
	"math"
	"math/rand/v2"
	"slices"
	"sort"
)

const (
	// cornerEps treats wall contacts this close together in time as one
	// corner contact (one bounce, both velocity components reversed).
	cornerEps = 1e-9
	// timeEps absorbs float error when comparing accumulated simulation time.
	timeEps = 1e-9
	// maxContactsPerStep stops a degenerate shell from looping forever.
	maxContactsPerStep = 8
	// barrelGap is the clearance between the tank edge and a new shell's edge.
	barrelGap = 2
)

// Config holds the gameplay constants from docs/PROTOCOL.md. Times are seconds.
// A zero BurstShots or MaxBounces switches that rule off.
type Config struct {
	Width, Height           float64
	TankRadius, ShellRadius float64
	TankSpeed, TurnRate     float64
	ShellSpeed              float64
	ShellLife, FireCooldown float64

	// Holden, Dec 2: shots come in bursts, shells bounce a limited number of
	// times, and power-ups (abilities.go) are used with E.
	BurstShots int     // shots before a reload
	ReloadTime float64 // reload after a burst; also how long a pause refills it
	MaxBounces int     // bounces per shell; the next contact removes it
	Hearts     int     // hits a tank takes before it is out; 0 means 1 (one hit ends the round)
	MegaHearts int     // the mega power-up sets a tank's hearts to this

	PickupRadius float64 // a tank collects a pickup within TankRadius + this
	BoostFactor  float64 // speed power-up multiplier
	BoostTime    float64
	SprayShells  int
	SpraySpread  float64 // radians from the barrel to each edge of the fan
	MissileSpeed float64
	BlastRadius  float64 // tank centers within this of an explosion are hit
	CageDelay    float64 // wall power-up: turrets pop up for this long...
	CageSpray    float64 // ...then spray for this long, then the caged tank blows up
	NukeDelay    float64 // nuke: warning before the arena explodes
	LaserBounces int     // laser: ricochets before the beam ends
	LaserRange   float64 // laser: total beam length
	FreezeTime   float64 // freeze ray: how long opponents are frozen
	MineArm      float64 // mine: seconds before it can go off
	MineTrigger  float64 // mine: an opponent this close sets it off
	MineBlast    float64 // mine: tanks within this are hit
}

// DefaultConfig returns the proposed constants (UNVERIFIED, tune on both laptops).
func DefaultConfig() Config {
	return Config{
		Width: 960, Height: 540,
		TankRadius: 18, ShellRadius: 5,
		TankSpeed: 140, TurnRate: 2.6,
		ShellSpeed:   320,
		ShellLife:    10,
		FireCooldown: 0.4,

		BurstShots: 3, ReloadTime: 2, MaxBounces: 3,
		Hearts: 3, MegaHearts: 6,

		PickupRadius: 14,
		BoostFactor:  2, BoostTime: 6,
		SprayShells: 5, SpraySpread: 20 * math.Pi / 180,
		MissileSpeed: 260, BlastRadius: 70,
		CageDelay: 0.5, CageSpray: 2, NukeDelay: 2,
		LaserBounces: 3, LaserRange: 2400, FreezeTime: 2.5,
		MineArm: 0.5, MineTrigger: 30, MineBlast: 60,
	}
}

// Tank is a player's tank. Heading is radians, 0 = +x, positive = clockwise on screen.
type Tank struct {
	ID          string
	X, Y        float64
	Heading     float64
	Alive       bool
	Power       string // held power-up kind, "" for none
	Hearts      int    // hits left before the tank is out (Holden, Dec 2: 3; mega: 6)
	lastFireAt  float64
	burst       int     // shots fired in the current burst
	reloadAt    float64 // no firing before this time
	boostUntil  float64
	frozenUntil float64
	drive       int // held input: -1 reverse, 0, 1 forward
	turn        int // held input: -1 counter-clockwise, 0, 1 clockwise
}

// Shell is a live projectile.
type Shell struct {
	ID      int
	Owner   string
	X, Y    float64
	VX, VY  float64
	BornAt  float64
	Bounced bool
	Bounces int
	Missile bool // explodes on its first contact instead of bouncing
	Turret  bool // fired by a wall power-up's turrets
}

// Bounce is a wall contact. X, Y is the shell center at contact; VX, VY is the
// outgoing velocity.
type Bounce struct {
	ShellID int
	Owner   string
	X, Y    float64
	VX, VY  float64
}

// Hit is a shell, blast or gauntlet reaching a tank. At is seconds into the
// Step that found it. Kind is "" for a plain shell, else a Cause.
type Hit struct {
	ShellID int
	Shooter string
	Victim  string
	At      float64
	Kind    string
}

// Result ends a round. A draw has every field empty. Cause is "" for a plain
// shell hit, else CauseMissile, CauseGauntlet or CauseTurret.
type Result struct {
	Winner     string
	Shooter    string
	Eliminated string
	Cause      string
}

// Events is what one Step produced. Result is set on the step that ends the
// round.
type Events struct {
	Bounces []Bounce
	Hits    []Hit
	Effects []Effect
	Result  *Result
}

// Box is a solid, axis-aligned prop centered at X, Y: Length along x and Width
// along y. Shells bounce off it and tanks cannot drive into it.
type Box struct {
	X, Y          float64
	Length, Width float64
}

// Spawn places a tank at the start of a round.
type Spawn struct {
	ID      string
	X, Y    float64
	Heading float64
}

// Layout is a map's geometry. The zero value is the open arena with the
// default spawns.
type Layout struct {
	Spawns  []Spawn
	Boxes   []Box
	Pickups []Pickup // power-ups on the field at round start; IDs are assigned
}

// DefaultSpawns are P1 and P2's places when a layout names none.
var DefaultSpawns = []Spawn{
	{ID: "P1", X: 160, Y: 270, Heading: 0},
	{ID: "P2", X: 800, Y: 270, Heading: math.Pi},
}

// World is the simulation state of one round.
type World struct {
	Cfg     Config
	Time    float64
	Tanks   []*Tank
	Shells  []*Shell
	Boxes   []Box // the map's props plus any cage walls standing
	Pickups []Pickup
	// Rand chooses gauntlet victims and wall targets; nil uses a fixed seed.
	Rand *rand.Rand

	props        []Box // the map's props alone
	cages        []*cage
	nukes        []nuke
	Mines        []Mine // dropped mines waiting for an opponent
	nextMineID   int
	pendingHits  []Hit    // from Use, resolved by the next Step
	pendingFX    []Effect // from Use, reported by the next Step
	nextShellID  int
	nextPickupID int
	result       *Result
}

// NewWorld builds a round on layout: its props, pickups, and P1 and P2 at its
// spawns (DefaultSpawns when it has none).
func NewWorld(cfg Config, layout Layout) *World {
	spawns := layout.Spawns
	if len(spawns) == 0 {
		spawns = DefaultSpawns
	}
	w := &World{Cfg: cfg, props: slices.Clone(layout.Boxes)}
	w.Boxes = slices.Clone(w.props)
	for _, sp := range spawns {
		w.Tanks = append(w.Tanks, &Tank{ID: sp.ID, X: sp.X, Y: sp.Y, Heading: sp.Heading, Alive: true,
			Hearts: max(cfg.Hearts, 1), lastFireAt: math.Inf(-1)})
	}
	for _, p := range layout.Pickups {
		w.nextPickupID++
		p.ID = w.nextPickupID
		w.Pickups = append(w.Pickups, p)
	}
	return w
}

// Tank returns the tank with the given ID, or nil.
func (w *World) Tank(id string) *Tank {
	for _, t := range w.Tanks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// SetInput records the held drive and turn for tank id, each clamped to -1, 0
// or 1. Unknown tanks are ignored.
func (w *World) SetInput(id string, drive, turn int) {
	if t := w.Tank(id); t != nil {
		t.drive, t.turn = sign(drive), sign(turn)
	}
}

// Over reports whether the round has a result. An ended world no longer moves.
func (w *World) Over() bool { return w.result != nil }

// AddShell inserts a shell directly (test shells, fixtures).
func (w *World) AddShell(owner string, x, y, vx, vy float64) *Shell {
	w.nextShellID++
	s := &Shell{ID: w.nextShellID, Owner: owner, X: x, Y: y, VX: vx, VY: vy, BornAt: w.Time}
	w.Shells = append(w.Shells, s)
	return s
}

// Fire spawns a shell just beyond the barrel of tank id, respecting the
// per-shot cooldown and the burst: after BurstShots shots the tank reloads
// for ReloadTime, and a pause of ReloadTime refills the burst.
func (w *World) Fire(id string) (*Shell, bool) {
	t := w.Tank(id)
	c := w.Cfg
	if t == nil || !t.Alive || w.Over() || w.Time-t.lastFireAt < c.FireCooldown-timeEps ||
		w.Time < t.reloadAt-timeEps || w.frozen(t) {
		return nil, false
	}
	if w.Time-t.lastFireAt >= c.ReloadTime-timeEps {
		t.burst = 0
	}
	t.lastFireAt = w.Time
	if c.BurstShots > 0 {
		t.burst++
		if t.burst >= c.BurstShots {
			t.burst = 0
			t.reloadAt = w.Time + c.ReloadTime
		}
	}
	return w.spawnShell(t, t.Heading, c.ShellSpeed), true
}

// spawnShell launches a shell from t's barrel along angle at speed.
func (w *World) spawnShell(t *Tank, angle, speed float64) *Shell {
	c := w.Cfg
	d := c.TankRadius + c.ShellRadius + barrelGap
	cos, sin := math.Cos(angle), math.Sin(angle)
	// A barrel inside a prop: the shell starts where its center first touches
	// the prop along the barrel, so its first Step bounces it straight back
	// (the same rule as firing point-blank into a wall).
	if pc, ok := w.firstBoxContact(t.X, t.Y, cos, sin, c.ShellRadius); ok && pc.t < d {
		d = pc.t
	}
	// Clamp into the arena: a tank flush against a wall still fires, and the
	// shell's first Step registers the immediate wall contact.
	x := clamp(t.X+cos*d, c.ShellRadius, c.Width-c.ShellRadius)
	y := clamp(t.Y+sin*d, c.ShellRadius, c.Height-c.ShellRadius)
	return w.AddShell(t.ID, x, y, cos*speed, sin*speed)
}

// Step advances the world by dt seconds. Effects and hits from Use since the
// last step come first, then cages (abilities.go); then tanks move and collect
// pickups; then each shell is swept along its path, bouncing off walls and
// props and stopping at the first tank it reaches. Tanks hit during the step
// are eliminated only after every shell has moved, so two tanks hit in the
// same step is a draw.
func (w *World) Step(dt float64) Events {
	if w.Over() {
		return Events{}
	}
	w.Time += dt
	var ev Events
	ev.Effects, w.pendingFX = append(ev.Effects, w.pendingFX...), nil
	ev.Hits, w.pendingHits = append(ev.Hits, w.pendingHits...), nil
	w.updateCages(&ev)
	w.updateNukes(&ev)
	w.moveTanks(dt)
	w.collectPickups(&ev)
	w.updateMines(&ev)

	spent := make(map[*Shell]bool)
	for _, s := range w.Shells {
		if w.moveShell(s, dt, &ev) {
			spent[s] = true
		}
	}
	w.removeShells(spent)
	if len(ev.Hits) > 0 {
		if res := w.resolve(ev.Hits, &ev); res != nil {
			w.result = res
			ev.Result = res
		}
	}
	return ev
}

// moveTanks turns and drives each live tank, keeping it inside the arena and
// out of the other tank (Henry, Dec 1: tanks block each other).
func (w *World) moveTanks(dt float64) {
	c := w.Cfg
	for _, t := range w.Tanks {
		if !t.Alive || w.frozen(t) {
			continue
		}
		t.Heading += float64(t.turn) * c.TurnRate * dt
		speed := c.TankSpeed
		if w.Time <= t.boostUntil+timeEps && c.BoostFactor > 0 {
			speed *= c.BoostFactor
		}
		d := float64(t.drive) * speed * dt
		if d == 0 {
			continue
		}
		x := clamp(t.X+math.Cos(t.Heading)*d, c.TankRadius, c.Width-c.TankRadius)
		y := clamp(t.Y+math.Sin(t.Heading)*d, c.TankRadius, c.Height-c.TankRadius)
		t.X, t.Y = w.unblock(t, x, y)
	}
}

// unblock returns where t may move instead of (x, y) so that it overlaps
// neither the other live tank nor a prop. An overlapping target is pushed back
// out to touching distance (along the line between tank centers, or from a
// prop's nearest point), which stops a head-on drive and lets an off-center
// one slide along or around. Tanks never push each other. If the result still
// does not fit (squeezed, or pushed out of the arena), t stays put.
func (w *World) unblock(t *Tank, x, y float64) (float64, float64) {
	R := w.Cfg.TankRadius
	for _, o := range w.Tanks {
		if o == t || !o.Alive {
			continue
		}
		dx, dy := x-o.X, y-o.Y
		dist := math.Hypot(dx, dy)
		if dist >= 2*R {
			continue
		}
		if dist == 0 {
			return t.X, t.Y
		}
		x, y = o.X+dx/dist*2*R, o.Y+dy/dist*2*R
	}
	for _, b := range w.Boxes {
		var ok bool
		if x, y, ok = pushOutOfBox(b, x, y, R); !ok {
			return t.X, t.Y
		}
	}
	if !w.fits(t, x, y) {
		return t.X, t.Y
	}
	return x, y
}

// moveShell sweeps s through dt seconds. At each contact along the path it
// either reflects off a wall or prop and spends the remaining time, or stops at
// a tank and records the hit. A missile explodes at its first contact instead,
// and a shell that has used its MaxBounces is removed at its next contact.
// Bounces, hits and effects go into ev. It reports whether s is spent.
func (w *World) moveShell(s *Shell, dt float64, ev *Events) bool {
	r := w.Cfg.ShellRadius
	minX, maxX := r, w.Cfg.Width-r
	minY, maxY := r, w.Cfg.Height-r
	elapsed := 0.0
	for i := 0; i < maxContactsPerStep; i++ {
		remaining := dt - elapsed
		// Only walls the shell is moving toward count; a shell touching a wall
		// it is moving away from has no contact (zero-time contacts ignored).
		tx := timeToWall(s.X, s.VX, minX, maxX)
		ty := timeToWall(s.Y, s.VY, minY, maxY)
		prop, hasProp := w.firstBoxContact(s.X, s.Y, s.VX, s.VY, r)
		tProp := math.Inf(1)
		if hasProp {
			tProp = prop.t
		}
		t := math.Min(math.Min(tx, ty), tProp)

		if tank, tTank := w.firstTankContact(s); tank != nil && tTank <= t && tTank <= remaining {
			s.X += s.VX * tTank
			s.Y += s.VY * tTank
			if s.Missile {
				w.explode(s, elapsed+tTank, ev)
				return true
			}
			kind := ""
			if s.Turret {
				kind = CauseTurret
			}
			ev.Hits = append(ev.Hits, Hit{ShellID: s.ID, Shooter: s.Owner, Victim: tank.ID, At: elapsed + tTank, Kind: kind})
			return true
		}
		if t > remaining {
			break
		}
		if s.Missile || (w.Cfg.MaxBounces > 0 && s.Bounces >= w.Cfg.MaxBounces) {
			// Move to the contact point: a missile explodes there; a shell out
			// of bounces simply disappears (no bounce message).
			if tProp <= t+cornerEps {
				s.X, s.Y = prop.x, prop.y
			} else {
				s.X += s.VX * t
				s.Y += s.VY * t
			}
			if s.Missile {
				w.explode(s, elapsed+t, ev)
			}
			return true
		}
		// Every surface touched at this moment counts as one bounce: a wall
		// corner, or the crease where a prop meets a wall.
		propHit := tProp <= t+cornerEps
		if propHit {
			s.X, s.Y = prop.x, prop.y
		} else {
			s.X += s.VX * t
			s.Y += s.VY * t
		}
		if tx <= t+cornerEps {
			s.X = wallAt(s.VX, minX, maxX)
			s.VX = -s.VX
		}
		if ty <= t+cornerEps {
			s.Y = wallAt(s.VY, minY, maxY)
			s.VY = -s.VY
		}
		if propHit {
			s.VX, s.VY = reflect(s.VX, s.VY, prop.nx, prop.ny)
		}
		// From here on the shooter is a valid target, even within this step.
		s.Bounced = true
		s.Bounces++
		ev.Bounces = append(ev.Bounces, Bounce{ShellID: s.ID, Owner: s.Owner, X: s.X, Y: s.Y, VX: s.VX, VY: s.VY})
		elapsed += t
	}
	remaining := dt - elapsed
	s.X += s.VX * remaining
	s.Y += s.VY * remaining
	return false
}

// firstTankContact returns the eligible tank s reaches first along its
// current straight path and the time until contact, or nil. A shell ignores
// its own shooter until its first bounce.
func (w *World) firstTankContact(s *Shell) (*Tank, float64) {
	var first *Tank
	best := math.Inf(1)
	for _, t := range w.Tanks {
		if !t.Alive || (t.ID == s.Owner && !s.Bounced) {
			continue
		}
		at, ok := contactTime(s.X-t.X, s.Y-t.Y, s.VX, s.VY, w.Cfg.TankRadius+w.Cfg.ShellRadius)
		if ok && at < best {
			first, best = t, at
		}
	}
	return first, best
}

// contactTime solves |d + v·t| = rad for the first t >= 0, where d is the
// shell's offset from the tank center. A shell already overlapping counts
// only while it is still moving toward the center.
func contactTime(dx, dy, vx, vy, rad float64) (float64, bool) {
	b := dx*vx + dy*vy // half the quadratic's b term
	if b >= 0 {
		return 0, false // moving away or tangent: no contact ahead
	}
	c := dx*dx + dy*dy - rad*rad
	if c <= 0 {
		return 0, true
	}
	a := vx*vx + vy*vy
	disc := b*b - a*c
	if disc < 0 {
		return 0, false
	}
	return (-b - math.Sqrt(disc)) / a, true
}

// resolve applies a step's hits in time order and returns the round result,
// or nil when nobody was eliminated. Each hit costs a heart (Holden, Dec 2);
// the hit that takes the last one eliminates the tank, and a gauntlet snap
// eliminates it outright. Both tanks eliminated in one step is a draw (Holden,
// Dec 1); otherwise the victim's eliminating hit names the shooter and cause.
func (w *World) resolve(hits []Hit, ev *Events) *Result {
	sorted := slices.Clone(hits)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At < sorted[j].At })
	eliminated := map[string]Hit{}
	var victims []string
	for _, h := range sorted {
		t := w.Tank(h.Victim)
		if t == nil || !t.Alive {
			continue
		}
		if _, done := eliminated[h.Victim]; done {
			continue
		}
		if lethal(h.Kind) {
			t.Hearts = 0
		} else {
			t.Hearts--
		}
		if t.Hearts > 0 {
			ev.Effects = append(ev.Effects, Effect{Kind: FXHurt, X: t.X, Y: t.Y, Owner: h.Shooter, Target: t.ID,
				Hearts: t.Hearts})
			continue
		}
		eliminated[h.Victim] = h
		victims = append(victims, h.Victim)
	}
	if len(victims) == 0 {
		return nil
	}
	for _, id := range victims {
		w.Tank(id).Alive = false
	}
	var survivors []string
	for _, t := range w.Tanks {
		if t.Alive {
			survivors = append(survivors, t.ID)
		}
	}
	if len(victims) > 1 || len(survivors) == 0 {
		return &Result{}
	}
	h := eliminated[victims[0]]
	res := &Result{Shooter: h.Shooter, Eliminated: h.Victim, Cause: h.Kind}
	if len(survivors) == 1 {
		res.Winner = survivors[0]
	}
	return res
}

// removeShells drops spent shells and those past their lifetime.
func (w *World) removeShells(spent map[*Shell]bool) {
	live := w.Shells[:0]
	for _, s := range w.Shells {
		if !spent[s] && w.Time-s.BornAt < w.Cfg.ShellLife-timeEps {
			live = append(live, s)
		}
	}
	clear(w.Shells[len(live):])
	w.Shells = live
}

// timeToWall is the time until pos reaches the wall it is moving toward, at
// least 0 (a shell already at or past that wall contacts it immediately), or
// +Inf when not moving on this axis.
func timeToWall(pos, v, lo, hi float64) float64 {
	switch {
	case v > 0:
		return math.Max(0, (hi-pos)/v)
	case v < 0:
		return math.Max(0, (lo-pos)/v)
	default:
		return math.Inf(1)
	}
}

// wallAt is the coordinate of the wall a shell moving with velocity v contacts.
func wallAt(v, lo, hi float64) float64 {
	if v > 0 {
		return hi
	}
	return lo
}

func clamp(v, lo, hi float64) float64 { return math.Min(hi, math.Max(lo, v)) }

func sign(v int) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	default:
		return 0
	}
}
