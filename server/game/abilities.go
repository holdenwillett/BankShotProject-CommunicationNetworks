package game

// Power-ups (Holden, Dec 2): pickups on the field, one held per tank, used
// with E. Every effect stays inside the simulation so both browsers see the
// same thing; the room only forwards Events and state (docs/PROTOCOL.md).
// Effects that are only a show (turret bullets, the laser beam, the nuke's
// fireball) are sent as fx, never as shells, so they add no bounce rows to
// the timing log.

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
	PowerNuke     = "nuke"
	PowerLaser    = "laser"
	PowerFreeze   = "freeze"
	PowerMine     = "mine"
)

// Powers lists every kind, for random pickups.
var Powers = []string{PowerSpray, PowerMissile, PowerMega, PowerGauntlet, PowerSpeed, PowerWall,
	PowerNuke, PowerLaser, PowerFreeze, PowerMine}

// Causes of elimination other than a plain shell (Result.Cause, Hit.Kind).
const (
	CauseMissile  = "missile"
	CauseGauntlet = "gauntlet"
	CauseTurret   = "turret"
	CauseNuke     = "nuke"
	CauseLaser    = "laser"
	CauseMine     = "mine"
)

// lethal kinds eliminate outright, whatever the tank's hearts.
func lethal(kind string) bool {
	return kind == CauseGauntlet || kind == CauseTurret || kind == CauseNuke
}

// Effect kinds: one-off moments for the browsers to animate.
const (
	FXPickup    = "pickup"    // Owner collected Power at X, Y
	FXUse       = "use"       // Owner used Power
	FXExplosion = "explosion" // a missile or mine burst at X, Y with radius R
	FXHurt      = "hurt"      // Target lost a heart and has Hearts left
	FXSnap      = "snap"      // the gauntlet removed Target
	FXCage      = "cage"      // Owner caged Target at X, Y (cage half-size R); turrets pop up, spray, and at Dur s it blows up
	FXTankBoom  = "tankboom"  // the caged Target blew up at X, Y
	FXNuke      = "nuke"      // Owner's nuke goes off in Dur s (warning)
	FXNukeBlast = "nukeblast" // the whole arena explodes
	FXLaser     = "laser"     // Owner's beam along Points
	FXFreeze    = "freeze"    // Target is frozen for Dur s
	FXMine      = "mine"      // Owner dropped a mine at X, Y
)

// Pickup is a power-up waiting on the field.
type Pickup struct {
	ID   int
	Kind string
	X, Y float64
}

// Mine is a dropped mine. It goes off when an opponent of Owner comes within
// MineTrigger, once armed.
type Mine struct {
	ID    int
	Owner string
	X, Y  float64
	ArmAt float64
}

// Effect is something that happened this step that the browsers should show.
type Effect struct {
	Kind          string
	X, Y, R       float64
	Owner, Target string
	Power         string
	Hearts        int          // FXHurt: hearts left
	Dur           float64      // FXCage, FXNuke, FXFreeze: seconds the show lasts
	Points        [][2]float64 // FXLaser: the beam's path
}

// cage is a wall power-up: four walls around a tank, turrets that pop up and
// spray it, then the tank blows up.
type cage struct {
	owner, target string
	walls         []Box
	killAt, until float64
	done          bool
}

// nuke is a launched nuke waiting to go off.
type nuke struct {
	owner string
	at    float64
}

const (
	cageGap    = 14  // free space between the caged tank's edge and its walls
	cageThick  = 10  // wall thickness
	cageLinger = 0.4 // the walls stay up this long after the tank blows up
)

func (w *World) rng() *rand.Rand {
	if w.Rand == nil {
		w.Rand = rand.New(rand.NewPCG(1, 2))
	}
	return w.Rand
}

func (w *World) frozen(t *Tank) bool { return w.Time < t.frozenUntil-timeEps }

// FrozenLeft is how many seconds tank t stays frozen (0 when it isn't).
func (w *World) FrozenLeft(t *Tank) float64 {
	if !w.frozen(t) {
		return 0
	}
	return t.frozenUntil - w.Time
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

func (w *World) opponents(id string) []*Tank {
	var out []*Tank
	for _, o := range w.Tanks {
		if o.Alive && o.ID != id {
			out = append(out, o)
		}
	}
	return out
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
		opp := w.opponents(id)
		if len(opp) == 0 {
			return false
		}
		w.cageTank(id, opp[w.rng().IntN(len(opp))])
	case PowerNuke:
		w.nukes = append(w.nukes, nuke{owner: id, at: w.Time + c.NukeDelay})
		w.pendingFX = append(w.pendingFX, Effect{Kind: FXNuke, X: c.Width / 2, Y: c.Height / 2, Owner: id, Dur: c.NukeDelay})
	case PowerLaser:
		w.fireLaser(t)
	case PowerFreeze:
		opp := w.opponents(id)
		if len(opp) == 0 {
			return false
		}
		for _, o := range opp {
			o.frozenUntil = w.Time + c.FreezeTime
			w.pendingFX = append(w.pendingFX, Effect{Kind: FXFreeze, X: o.X, Y: o.Y, Owner: id, Target: o.ID, Dur: c.FreezeTime})
		}
	case PowerMine:
		w.dropMine(t)
	default:
		return false
	}
	w.pendingFX = append(w.pendingFX, Effect{Kind: FXUse, X: t.X, Y: t.Y, Owner: id, Power: t.Power})
	t.Power = ""
	return true
}

// cageTank stands four walls around v. The client shows 4 turrets popping up
// (CageDelay) and spraying it (CageSpray); then v blows up.
func (w *World) cageTank(owner string, v *Tank) {
	c := w.Cfg
	h := c.TankRadius + cageGap // inner half-size
	span := 2 * (h + cageThick)
	mid := h + cageThick/2
	show := c.CageDelay + c.CageSpray
	w.cages = append(w.cages, &cage{owner: owner, target: v.ID,
		killAt: w.Time + show, until: w.Time + show + cageLinger,
		walls: []Box{
			{X: v.X, Y: v.Y - mid, Length: span, Width: cageThick},
			{X: v.X, Y: v.Y + mid, Length: span, Width: cageThick},
			{X: v.X - mid, Y: v.Y, Length: cageThick, Width: span},
			{X: v.X + mid, Y: v.Y, Length: cageThick, Width: span},
		}})
	w.rebuildBoxes()
	w.pendingFX = append(w.pendingFX, Effect{Kind: FXCage, X: v.X, Y: v.Y, R: h + cageThick, Owner: owner,
		Target: v.ID, Dur: show})
}

// updateCages blows up caged tanks at the end of the spray and takes cages
// down when they expire or their tank is already gone.
func (w *World) updateCages(ev *Events) {
	changed := false
	kept := w.cages[:0]
	for _, c := range w.cages {
		v := w.Tank(c.target)
		if !c.done && (v == nil || !v.Alive) {
			changed = true // knocked out some other way: no show to finish
			continue
		}
		if !c.done && w.Time >= c.killAt-timeEps {
			c.done = true
			ev.Hits = append(ev.Hits, Hit{Shooter: c.owner, Victim: v.ID, Kind: CauseTurret})
			ev.Effects = append(ev.Effects, Effect{Kind: FXTankBoom, X: v.X, Y: v.Y, R: 50, Owner: c.owner, Target: v.ID})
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

// updateNukes sets off due nukes: the whole arena explodes and every tank
// except the one that launched it is wiped out.
func (w *World) updateNukes(ev *Events) {
	kept := w.nukes[:0]
	for _, n := range w.nukes {
		if w.Time < n.at-timeEps {
			kept = append(kept, n)
			continue
		}
		ev.Effects = append(ev.Effects, Effect{Kind: FXNukeBlast, X: w.Cfg.Width / 2, Y: w.Cfg.Height / 2,
			R: math.Hypot(w.Cfg.Width, w.Cfg.Height), Owner: n.owner})
		for _, o := range w.opponents(n.owner) {
			ev.Hits = append(ev.Hits, Hit{Shooter: n.owner, Victim: o.ID, Kind: CauseNuke})
		}
	}
	w.nukes = kept
}

// fireLaser traces an instant beam from t's barrel: it ricochets off walls and
// props up to LaserBounces times and costs the first tank it reaches a heart
// (t itself only after a ricochet).
func (w *World) fireLaser(t *Tank) {
	c := w.Cfg
	dx, dy := math.Cos(t.Heading), math.Sin(t.Heading)
	x, y := t.X+dx*(c.TankRadius+2), t.Y+dy*(c.TankRadius+2)
	pts := [][2]float64{{x, y}}
	left := c.LaserRange
	bounced := false
	for b := 0; left > 0; b++ {
		tx := timeToWall(x, dx, 0, c.Width)
		ty := timeToWall(y, dy, 0, c.Height)
		prop, hasProp := w.firstBoxContact(x, y, dx, dy, 0)
		tp := math.Inf(1)
		if hasProp {
			tp = prop.t
		}
		tw := math.Min(math.Min(tx, ty), tp)
		var hit *Tank
		best := math.Inf(1)
		for _, o := range w.Tanks {
			if !o.Alive || (o == t && !bounced) {
				continue
			}
			if at, ok := contactTime(x-o.X, y-o.Y, dx, dy, c.TankRadius); ok && at < best {
				hit, best = o, at
			}
		}
		if hit != nil && best <= tw && best <= left {
			x, y = x+dx*best, y+dy*best
			pts = append(pts, [2]float64{x, y})
			w.pendingHits = append(w.pendingHits, Hit{Shooter: t.ID, Victim: hit.ID, Kind: CauseLaser})
			break
		}
		if math.IsInf(tw, 1) || tw >= left {
			x, y = x+dx*left, y+dy*left
			pts = append(pts, [2]float64{x, y})
			break
		}
		x, y = x+dx*tw, y+dy*tw
		left -= tw
		if tp <= tw+cornerEps {
			x, y = prop.x, prop.y
		}
		pts = append(pts, [2]float64{x, y})
		if b >= c.LaserBounces {
			break // out of ricochets: the beam ends on this surface
		}
		if tp <= tw+cornerEps {
			dx, dy = reflect(dx, dy, prop.nx, prop.ny)
		}
		if tx <= tw+cornerEps {
			dx = -dx
		}
		if ty <= tw+cornerEps {
			dy = -dy
		}
		bounced = true
	}
	w.pendingFX = append(w.pendingFX, Effect{Kind: FXLaser, X: pts[0][0], Y: pts[0][1], Owner: t.ID, Points: pts})
}

// dropMine leaves a mine just behind t.
func (w *World) dropMine(t *Tank) {
	c := w.Cfg
	d := c.TankRadius + 14
	x := clamp(t.X-math.Cos(t.Heading)*d, 10, c.Width-10)
	y := clamp(t.Y-math.Sin(t.Heading)*d, 10, c.Height-10)
	w.nextMineID++
	w.Mines = append(w.Mines, Mine{ID: w.nextMineID, Owner: t.ID, X: x, Y: y, ArmAt: w.Time + c.MineArm})
	w.pendingFX = append(w.pendingFX, Effect{Kind: FXMine, X: x, Y: y, Owner: t.ID})
}

// updateMines sets off armed mines with an opponent of their owner nearby.
// The blast costs every tank within MineBlast a heart, the owner included.
func (w *World) updateMines(ev *Events) {
	c := w.Cfg
	kept := w.Mines[:0]
	for _, m := range w.Mines {
		trip := false
		if w.Time >= m.ArmAt-timeEps {
			for _, o := range w.opponents(m.Owner) {
				if math.Hypot(o.X-m.X, o.Y-m.Y) <= c.MineTrigger {
					trip = true
				}
			}
		}
		if !trip {
			kept = append(kept, m)
			continue
		}
		ev.Effects = append(ev.Effects, Effect{Kind: FXExplosion, X: m.X, Y: m.Y, R: c.MineBlast, Owner: m.Owner})
		for _, o := range w.Tanks {
			if o.Alive && math.Hypot(o.X-m.X, o.Y-m.Y) <= c.MineBlast {
				ev.Hits = append(ev.Hits, Hit{Shooter: m.Owner, Victim: o.ID, Kind: CauseMine})
			}
		}
	}
	w.Mines = kept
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
