// Package game is the authoritative Bankshot simulation. It has no I/O: the
// room calls Step at a fixed rate and turns the returned events into messages.
//
// Time is simulation time (seconds of Step), never wall-clock time, so a test
// run is fully deterministic.
package game

import "math"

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
type Config struct {
	Width, Height           float64
	TankRadius, ShellRadius float64
	TankSpeed, TurnRate     float64
	ShellSpeed              float64
	ShellLife, FireCooldown float64
}

// DefaultConfig returns the proposed constants (UNVERIFIED, tune on both laptops).
func DefaultConfig() Config {
	return Config{
		Width: 960, Height: 540,
		TankRadius: 18, ShellRadius: 5,
		TankSpeed: 140, TurnRate: 2.6,
		ShellSpeed:   320,
		ShellLife:    4,
		FireCooldown: 0.4,
	}
}

// Tank is a player's tank. Heading is radians, 0 = +x, positive = clockwise on screen.
type Tank struct {
	ID         string
	X, Y       float64
	Heading    float64
	Alive      bool
	lastFireAt float64
}

// Shell is a live projectile.
type Shell struct {
	ID      int
	Owner   string
	X, Y    float64
	VX, VY  float64
	BornAt  float64
	Bounced bool
}

// Bounce is a wall contact. X, Y is the shell center at contact; VX, VY is the
// outgoing velocity.
type Bounce struct {
	ShellID int
	Owner   string
	X, Y    float64
	VX, VY  float64
}

// World is the simulation state of one round.
type World struct {
	Cfg    Config
	Time   float64
	Tanks  []*Tank
	Shells []*Shell

	nextShellID int
}

// NewWorld places P1 and P2 at their spawns.
func NewWorld(cfg Config) *World {
	return &World{
		Cfg: cfg,
		Tanks: []*Tank{
			{ID: "P1", X: 160, Y: 270, Heading: 0, Alive: true, lastFireAt: math.Inf(-1)},
			{ID: "P2", X: 800, Y: 270, Heading: math.Pi, Alive: true, lastFireAt: math.Inf(-1)},
		},
	}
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

// AddShell inserts a shell directly (test shells, fixtures).
func (w *World) AddShell(owner string, x, y, vx, vy float64) *Shell {
	w.nextShellID++
	s := &Shell{ID: w.nextShellID, Owner: owner, X: x, Y: y, VX: vx, VY: vy, BornAt: w.Time}
	w.Shells = append(w.Shells, s)
	return s
}

// Fire spawns a shell just beyond the barrel of tank id, respecting the cooldown.
func (w *World) Fire(id string) (*Shell, bool) {
	t := w.Tank(id)
	if t == nil || !t.Alive || w.Time-t.lastFireAt < w.Cfg.FireCooldown-timeEps {
		return nil, false
	}
	t.lastFireAt = w.Time
	c := w.Cfg
	d := c.TankRadius + c.ShellRadius + barrelGap
	cos, sin := math.Cos(t.Heading), math.Sin(t.Heading)
	// Clamp into the arena: a tank flush against a wall still fires, and the
	// shell's first Step registers the immediate wall contact.
	x := clamp(t.X+cos*d, c.ShellRadius, c.Width-c.ShellRadius)
	y := clamp(t.Y+sin*d, c.ShellRadius, c.Height-c.ShellRadius)
	return w.AddShell(id, x, y, cos*c.ShellSpeed, sin*c.ShellSpeed), true
}

// Step advances the world by dt seconds and returns wall bounces in the order
// they happened.
func (w *World) Step(dt float64) []Bounce {
	w.Time += dt
	var bounces []Bounce
	for _, s := range w.Shells {
		bounces = w.moveShell(s, dt, bounces)
	}
	w.expireShells()
	return bounces
}

// moveShell sweeps s through dt seconds, reflecting at each wall contact along
// the way and consuming the remaining time after each one.
func (w *World) moveShell(s *Shell, dt float64, out []Bounce) []Bounce {
	r := w.Cfg.ShellRadius
	minX, maxX := r, w.Cfg.Width-r
	minY, maxY := r, w.Cfg.Height-r
	remaining := dt
	for i := 0; i < maxContactsPerStep; i++ {
		// Only walls the shell is moving toward count; a shell touching a wall
		// it is moving away from has no contact (zero-time contacts ignored).
		tx := timeToWall(s.X, s.VX, minX, maxX)
		ty := timeToWall(s.Y, s.VY, minY, maxY)
		t := math.Min(tx, ty)
		if t > remaining {
			break
		}
		s.X += s.VX * t
		s.Y += s.VY * t
		if tx <= t+cornerEps {
			s.X = wallAt(s.VX, minX, maxX)
			s.VX = -s.VX
		}
		if ty <= t+cornerEps {
			s.Y = wallAt(s.VY, minY, maxY)
			s.VY = -s.VY
		}
		s.Bounced = true
		out = append(out, Bounce{ShellID: s.ID, Owner: s.Owner, X: s.X, Y: s.Y, VX: s.VX, VY: s.VY})
		remaining -= t
	}
	s.X += s.VX * remaining
	s.Y += s.VY * remaining
	return out
}

func (w *World) expireShells() {
	live := w.Shells[:0]
	for _, s := range w.Shells {
		if w.Time-s.BornAt < w.Cfg.ShellLife-timeEps {
			live = append(live, s)
		}
	}
	for i := len(live); i < len(w.Shells); i++ {
		w.Shells[i] = nil
	}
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
