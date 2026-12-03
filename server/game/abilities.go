package game

// Power-ups (Holden, Dec 2): pickups on the field, one held per tank, used
// with E. Every effect stays inside the simulation so both browsers see the
// same thing; the room only forwards Events and state (docs/PROTOCOL.md).

import (
	"math"
	"math/rand/v2"
)

// Power-up kinds.
const (
	PowerSpray    = "spray"
	PowerMissile  = "missile"
	PowerMega     = "mega"
	PowerGauntlet = "gauntlet"
	PowerSpeed    = "speed"
	PowerWall     = "wall"
)

// Powers lists every kind, for random pickups.
var Powers = []string{PowerSpray, PowerMissile, PowerMega, PowerGauntlet, PowerSpeed, PowerWall}

// Causes of elimination other than a plain shell (Result.Cause, Hit.Kind).
const (
	CauseMissile  = "missile"
	CauseGauntlet = "gauntlet"
	CauseTurret   = "turret"
)

// Effect kinds: one-off moments for the browsers to animate.
const (
	FXPickup    = "pickup"    // Owner collected Power at X, Y
	FXUse       = "use"       // Owner used Power
	FXExplosion = "explosion" // a missile burst at X, Y with radius R
	FXHurt      = "hurt"      // Target lost a heart and has Hearts left
	FXSnap      = "snap"      // the gauntlet removed Target
	FXCage      = "cage"      // Owner caged Target at X, Y
	FXTurret    = "turret"    // the cage's turrets fired at Target
)

// Pickup is a power-up waiting on the field.
type Pickup struct {
	ID   int
	Kind string
	X, Y float64
}

// Effect is something that happened this step that the browsers should show.
type Effect struct {
	Kind          string
	X, Y, R       float64
	Owner, Target string
	Power         string
	Hearts        int // FXHurt: hearts left
}

// cage is a wall power-up: four walls around a tank, then turrets.
type cage struct {
	owner, target string
	x, y          float64 // the target's position when caged
	walls         []Box
	fireAt, until float64
	fired         bool
}

const (
	cageGap   = 14 // free space between the caged tank's edge and its walls
	cageThick = 10 // wall thickness
)

func (w *World) rng() *rand.Rand {
	if w.Rand == nil {
		w.Rand = rand.New(rand.NewPCG(1, 2))
	}
	return w.Rand
}

// Status is what the browser shows for tank t: shots left in the burst (0
// while reloading), reload seconds left, and speed-boost seconds left.
func (w *World) Status(t *Tank) (ammo int, reload, boost float64) {
	c := w.Cfg
	reload = math.Max(0, t.reloadAt-w.Time)
	if reload < timeEps {
		reload = 0
	}
	boost = math.Max(0, t.boostUntil-w.Time)
	if boost < timeEps {
		boost = 0
	}
	switch {
	case c.BurstShots <= 0:
		ammo = 1
	case reload > 0:
		ammo = 0
	case w.Time-t.lastFireAt >= c.ReloadTime-timeEps:
		ammo = c.BurstShots
	default:
		ammo = c.BurstShots - t.burst
	}
	return ammo, reload, boost
}

// Walls returns the cage walls standing now (not the map's props).
func (w *World) Walls() []Box {
	var out []Box
	for _, c := range w.cages {
		out = append(out, c.walls...)
	}
	return out
}

// collectPickups gives a pickup to the first empty-handed live tank on it.
func (w *World) collectPickups(ev *Events) {
	reach := w.Cfg.TankRadius + w.Cfg.PickupRadius
	kept := w.Pickups[:0]
	for _, p := range w.Pickups {
		taken := false
		for _, t := range w.Tanks {
			if t.Alive && t.Power == "" && math.Hypot(t.X-p.X, t.Y-p.Y) <= reach {
				t.Power = p.Kind
				ev.Effects = append(ev.Effects, Effect{Kind: FXPickup, X: p.X, Y: p.Y, Owner: t.ID, Power: p.Kind})
				taken = true
				break
			}
		}
		if !taken {
			kept = append(kept, p)
		}
	}
	w.Pickups = kept
}

// Use spends tank id's held power-up. It reports false (and keeps the
// power-up) when there is nothing to use it on, and false with nothing held.
func (w *World) Use(id string) bool {
	t := w.Tank(id)
	if t == nil || !t.Alive || w.Over() || t.Power == "" {
		return false
	}
	c := w.Cfg
	switch t.Power {
	case PowerSpray:
		n := max(c.SprayShells, 1)
		for i := 0; i < n; i++ {
			off := 0.0
			if n > 1 {
				off = -c.SpraySpread + 2*c.SpraySpread*float64(i)/float64(n-1)
			}
			w.spawnShell(t, t.Heading+off, c.ShellSpeed)
		}
	case PowerMissile:
		w.spawnShell(t, t.Heading, c.MissileSpeed).Missile = true
	case PowerMega: // Holden, Dec 2: health boost to MegaHearts (6)
		t.Hearts = max(t.Hearts, c.MegaHearts)
	case PowerSpeed:
		t.boostUntil = w.Time + c.BoostTime
	case PowerGauntlet:
		var alive []*Tank
		for _, o := range w.Tanks {
			if o.Alive {
				alive = append(alive, o)
			}
		}
		for _, i := range w.rng().Perm(len(alive))[:len(alive)/2] {
			v := alive[i]
			w.pendingHits = append(w.pendingHits, Hit{Shooter: id, Victim: v.ID, Kind: CauseGauntlet})
			w.pendingFX = append(w.pendingFX, Effect{Kind: FXSnap, X: v.X, Y: v.Y, Owner: id, Target: v.ID})
		}
	case PowerWall:
		var opponents []*Tank
		for _, o := range w.Tanks {
			if o.Alive && o.ID != id {
				opponents = append(opponents, o)
			}
		}
		if len(opponents) == 0 {
			return false
		}
		v := opponents[w.rng().IntN(len(opponents))]
		w.cageTank(id, v)
	default:
		return false
	}
	w.pendingFX = append(w.pendingFX, Effect{Kind: FXUse, X: t.X, Y: t.Y, Owner: id, Power: t.Power})
	t.Power = ""
	return true
}

// cageTank stands four walls around v; its turrets fire after CageDelay.
func (w *World) cageTank(owner string, v *Tank) {
	h := w.Cfg.TankRadius + cageGap // inner half-size
	span := 2 * (h + cageThick)
	mid := h + cageThick/2
	c := &cage{owner: owner, target: v.ID, x: v.X, y: v.Y,
		fireAt: w.Time + w.Cfg.CageDelay, until: w.Time + w.Cfg.CageTime,
		walls: []Box{
			{X: v.X, Y: v.Y - mid, Length: span, Width: cageThick},
			{X: v.X, Y: v.Y + mid, Length: span, Width: cageThick},
			{X: v.X - mid, Y: v.Y, Length: cageThick, Width: span},
			{X: v.X + mid, Y: v.Y, Length: cageThick, Width: span},
		}}
	w.cages = append(w.cages, c)
	w.rebuildBoxes()
	w.pendingFX = append(w.pendingFX, Effect{Kind: FXCage, X: v.X, Y: v.Y, R: h + cageThick, Owner: owner, Target: v.ID})
}

// updateCages fires due turrets and takes down expired cages.
func (w *World) updateCages(ev *Events) {
	changed := false
	kept := w.cages[:0]
	for _, c := range w.cages {
		if !c.fired && w.Time >= c.fireAt-timeEps {
			c.fired = true
			if v := w.Tank(c.target); v != nil && v.Alive {
				w.fireTurrets(c, v)
				ev.Effects = append(ev.Effects, Effect{Kind: FXTurret, X: v.X, Y: v.Y, Owner: c.owner, Target: v.ID})
			}
		}
		if w.Time >= c.until-timeEps {
			changed = true
			continue
		}
		kept = append(kept, c)
	}
	w.cages = kept
	if changed {
		w.rebuildBoxes()
	}
}

// fireTurrets sends TurretShots shells inward at v from all around the cage.
func (w *World) fireTurrets(c *cage, v *Tank) {
	n := max(w.Cfg.TurretShots, 1)
	// Start each shell between the tank's edge and the cage wall.
	d := w.Cfg.TankRadius + w.Cfg.ShellRadius + cageGap/2
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		x, y := v.X+math.Cos(a)*d, v.Y+math.Sin(a)*d
		s := w.AddShell(c.owner, x, y, -math.Cos(a)*w.Cfg.ShellSpeed, -math.Sin(a)*w.Cfg.ShellSpeed)
		s.Turret = true
	}
}

// rebuildBoxes is the map's props plus every standing cage wall.
func (w *World) rebuildBoxes() {
	w.Boxes = append(w.Boxes[:0], w.props...)
	for _, c := range w.cages {
		w.Boxes = append(w.Boxes, c.walls...)
	}
}

// explode bursts missile s at its position: every live tank whose center is
// within BlastRadius is hit, the shooter included.
func (w *World) explode(s *Shell, at float64, ev *Events) {
	r := w.Cfg.BlastRadius
	ev.Effects = append(ev.Effects, Effect{Kind: FXExplosion, X: s.X, Y: s.Y, R: r, Owner: s.Owner})
	for _, t := range w.Tanks {
		if t.Alive && math.Hypot(t.X-s.X, t.Y-s.Y) <= r {
			ev.Hits = append(ev.Hits, Hit{ShellID: s.ID, Shooter: s.Owner, Victim: t.ID, At: at, Kind: CauseMissile})
		}
	}
}
