package game

// Holden's Dec 2 rules: a 3-shot burst with a 2 s reload, 3 bounces per shell,
// pickups and the six power-ups used with E (docs/PROTOCOL.md).

import (
	"math"
	"math/rand/v2"
	"testing"
)

// openWorld is the empty arena with a fixed random source.
func openWorld() *World {
	w := emptyWorld()
	w.Rand = rand.New(rand.NewPCG(1, 2))
	return w
}

func stepFor(w *World, seconds float64) Events {
	return stepN(w, int(math.Round(seconds/dt)))
}

func hasFX(ev Events, kind string) bool {
	for _, e := range ev.Effects {
		if e.Kind == kind {
			return true
		}
	}
	return false
}

func give(w *World, id, power string) *Tank {
	t := w.Tank(id)
	t.Power = power
	return t
}

func TestBurstThenReload(t *testing.T) {
	w := openWorld()
	place(w, "P1", 160, 100, 0)
	ammo := func() int { a, _, _ := w.Status(w.Tank("P1")); return a }
	if ammo() != 3 {
		t.Fatalf("ammo at start = %d, want 3", ammo())
	}
	for shot := 1; shot <= 3; shot++ {
		if _, ok := w.Fire("P1"); !ok {
			t.Fatalf("shot %d refused", shot)
		}
		if got := ammo(); got != 3-shot {
			t.Errorf("after shot %d ammo = %d, want %d", shot, got, 3-shot)
		}
		stepFor(w, 0.45) // past the 0.4 s per-shot cooldown
	}
	if _, reload, _ := w.Status(w.Tank("P1")); reload <= 0 || reload > 2 {
		t.Errorf("reload after the third shot = %v, want in (0, 2]", reload)
	}
	if _, ok := w.Fire("P1"); ok {
		t.Error("a fourth shot during the reload was accepted")
	}
	stepFor(w, 1.6) // 0.45 + 1.6 > 2 s after the third shot
	if _, ok := w.Fire("P1"); !ok {
		t.Error("fire refused after the 2 s reload")
	}
	if got := ammo(); got != 2 {
		t.Errorf("ammo after reload and one shot = %d, want 2", got)
	}
}

func TestBurstRefillsAfterAPause(t *testing.T) {
	w := openWorld()
	place(w, "P1", 160, 100, 0)
	w.Fire("P1")
	stepFor(w, 0.5)
	w.Fire("P1")
	stepFor(w, 2.05) // 2 s without firing: the burst count resets
	if a, reload, _ := w.Status(w.Tank("P1")); a != 3 || reload != 0 {
		t.Fatalf("after a 2 s pause ammo=%d reload=%v, want 3 and 0", a, reload)
	}
	for shot := 1; shot <= 3; shot++ {
		if _, ok := w.Fire("P1"); !ok {
			t.Fatalf("shot %d of a fresh burst refused", shot)
		}
		stepFor(w, 0.45)
	}
}

func TestShellBouncesThreeTimesThenDisappears(t *testing.T) {
	w := openWorld()
	place(w, "P1", 40, 40, 0)
	place(w, "P2", 40, 500, 0)
	// A shell bouncing straight up and down in an empty column: contacts at
	// about 0.83, 2.48, 4.14 and 5.80 s.
	s := w.AddShell("P1", 480, 270, 0, 320)
	var bounces []Bounce
	for i := 0; i < 60*12 && len(w.Shells) > 0; i++ {
		bounces = append(bounces, w.Step(dt).Bounces...)
	}
	if len(bounces) != 3 {
		t.Fatalf("%d bounces, want 3", len(bounces))
	}
	for _, sh := range w.Shells {
		if sh == s {
			t.Fatal("shell still alive after its 4th contact")
		}
	}
	if w.Time > 6 {
		t.Errorf("shell removed at t=%.2f, want at the 4th contact (~5.8 s)", w.Time)
	}
}

func TestPickupAndHold(t *testing.T) {
	w := NewWorld(DefaultConfig(), Layout{Pickups: []Pickup{{Kind: PowerSpeed, X: 200, Y: 270},
		{Kind: PowerMega, X: 240, Y: 270}}})
	w.Rand = rand.New(rand.NewPCG(1, 2))
	if len(w.Pickups) != 2 || w.Pickups[0].ID == w.Pickups[1].ID {
		t.Fatalf("pickups = %+v", w.Pickups)
	}
	w.SetInput("P1", 1, 0) // drive right over both
	ev := stepFor(w, 1)
	p1 := w.Tank("P1")
	if p1.Power != PowerSpeed {
		t.Fatalf("power = %q, want the first one driven over (speed)", p1.Power)
	}
	if len(w.Pickups) != 1 || w.Pickups[0].Kind != PowerMega {
		t.Errorf("while holding one, the second must stay on the field: %+v", w.Pickups)
	}
	if !hasFX(ev, FXPickup) {
		t.Error("no pickup effect")
	}
	if !w.Use("P1") || p1.Power != "" {
		t.Error("Use did not spend the held power-up")
	}
	if w.Use("P1") {
		t.Error("Use with nothing held was accepted")
	}
}

func TestSpeedDoublesForSixSeconds(t *testing.T) {
	w := openWorld()
	p1 := place(w, "P1", 100, 100, 0)
	give(w, "P1", PowerSpeed)
	w.Use("P1")
	w.SetInput("P1", 1, 0)
	stepFor(w, 1)
	if !near(p1.X, 100+280) {
		t.Errorf("boosted x after 1 s = %v, want 380", p1.X)
	}
	if _, _, boost := w.Status(p1); boost <= 4.9 || boost > 5+eps {
		t.Errorf("boost left = %v, want ~5", boost)
	}
	w.SetInput("P1", 0, 0)
	stepFor(w, 5.1)
	p1.X = 100
	w.SetInput("P1", 1, 0)
	stepFor(w, 1)
	if !near(p1.X, 100+140) {
		t.Errorf("speed after the boost ended = %v, want normal 140/s", p1.X-100)
	}
}

func TestSprayFiresAFanWithoutUsingAmmo(t *testing.T) {
	w := openWorld()
	place(w, "P1", 300, 270, 0)
	give(w, "P1", PowerSpray)
	if !w.Use("P1") {
		t.Fatal("spray refused")
	}
	if len(w.Shells) != 5 {
		t.Fatalf("%d shells, want 5", len(w.Shells))
	}
	angles := map[int]bool{}
	for _, s := range w.Shells {
		a := math.Atan2(s.VY, s.VX)
		if math.Abs(a) > 20*math.Pi/180+eps || !near(math.Hypot(s.VX, s.VY), 320) {
			t.Errorf("shell %+v outside the ±20° fan", *s)
		}
		angles[int(math.Round(a*180/math.Pi))] = true
	}
	if len(angles) != 5 {
		t.Errorf("fan angles %v, want 5 different", angles)
	}
	if a, _, _ := w.Status(w.Tank("P1")); a != 3 {
		t.Errorf("ammo after spray = %d, want 3", a)
	}
}

// heartsWorld uses the real default: 3 hearts per tank.
func heartsWorld() *World {
	w := NewWorld(DefaultConfig(), Layout{})
	w.Rand = rand.New(rand.NewPCG(1, 2))
	return w
}

// hitP2 sends one shell into P2 (at 600, 270) and steps until it lands.
func hitP2(w *World) Events {
	w.AddShell("P1", 560, 270, 320, 0)
	return stepFor(w, 0.2)
}

func TestThreeHeartsThenOut(t *testing.T) {
	w := heartsWorld()
	place(w, "P1", 160, 100, 0)
	p2 := place(w, "P2", 600, 270, math.Pi)
	if p2.Hearts != 3 || w.Tank("P1").Hearts != 3 {
		t.Fatalf("hearts at start = %d and %d, want 3 each", w.Tank("P1").Hearts, p2.Hearts)
	}
	for left := 2; left >= 1; left-- {
		ev := hitP2(w)
		if ev.Result != nil || !p2.Alive || p2.Hearts != left {
			t.Fatalf("after a hit: result %+v, alive %v, hearts %d; want %d left", ev.Result, p2.Alive, p2.Hearts, left)
		}
		if !hasFX(ev, FXHurt) {
			t.Error("no hurt effect for a lost heart")
		}
	}
	ev := hitP2(w)
	want := Result{Winner: "P1", Shooter: "P1", Eliminated: "P2"}
	if ev.Result == nil || *ev.Result != want || p2.Hearts != 0 {
		t.Fatalf("third hit: result %+v, hearts %d; want %+v", ev.Result, p2.Hearts, want)
	}
}

func TestMegaSetsSixHearts(t *testing.T) {
	w := heartsWorld()
	place(w, "P1", 160, 100, 0)
	p2 := place(w, "P2", 600, 270, math.Pi)
	hitP2(w) // down to 2
	give(w, "P2", PowerMega)
	w.Use("P2")
	if p2.Hearts != 6 {
		t.Fatalf("hearts after mega = %d, want 6", p2.Hearts)
	}
	for i := 0; i < 5; i++ {
		if ev := hitP2(w); ev.Result != nil {
			t.Fatalf("eliminated after %d hits with 6 hearts", i+1)
		}
	}
	if ev := hitP2(w); ev.Result == nil || ev.Result.Eliminated != "P2" {
		t.Fatalf("sixth hit: result %+v, want P2 out", ev.Result)
	}
}

func TestMissileExplodesAndHitsEveryoneInRange(t *testing.T) {
	// The missile flies right and explodes on the right wall (center x = 955).
	w := openWorld()
	place(w, "P1", 860, 270, 0) // 95 from the blast: outside its 70
	place(w, "P2", 300, 100, 0)
	give(w, "P1", PowerMissile)
	if !w.Use("P1") || len(w.Shells) != 1 || !w.Shells[0].Missile {
		t.Fatalf("missile not launched: %+v", w.Shells)
	}
	ev := stepFor(w, 1)
	if !hasFX(ev, FXExplosion) || len(ev.Bounces) != 0 || len(w.Shells) != 0 {
		t.Fatalf("effects %+v, bounces %d, shells %d; want one explosion, no bounce, missile gone",
			ev.Effects, len(ev.Bounces), len(w.Shells))
	}
	if ev.Result != nil {
		t.Fatalf("result %+v, want nobody in the blast", ev.Result)
	}

	w = openWorld()
	place(w, "P1", 900, 270, 0) // 55 from the blast: the shooter is caught
	place(w, "P2", 300, 100, 0)
	give(w, "P1", PowerMissile)
	w.Use("P1")
	ev = stepFor(w, 1)
	want := Result{Winner: "P2", Shooter: "P1", Eliminated: "P1", Cause: CauseMissile}
	if ev.Result == nil || *ev.Result != want {
		t.Fatalf("result %+v, want %+v", ev.Result, want)
	}

	w = openWorld()
	place(w, "P1", 160, 270, 0)
	place(w, "P2", 600, 270, math.Pi)
	give(w, "P1", PowerMissile)
	w.Use("P1")
	ev = stepFor(w, 2)
	want = Result{Winner: "P1", Shooter: "P1", Eliminated: "P2", Cause: CauseMissile}
	if ev.Result == nil || *ev.Result != want {
		t.Fatalf("direct hit: result %+v, want %+v", ev.Result, want)
	}
}

func TestGauntletSnapsHalfTheLobby(t *testing.T) {
	victims := map[string]int{}
	for seed := uint64(0); seed < 200; seed++ {
		w := emptyWorld()
		w.Rand = rand.New(rand.NewPCG(seed, 9))
		give(w, "P1", PowerGauntlet)
		w.Tank("P2").Hearts = 6 // the gauntlet snaps outright, whatever the hearts
		if !w.Use("P1") {
			t.Fatal("gauntlet refused")
		}
		ev := w.Step(dt)
		if ev.Result == nil || ev.Result.Cause != CauseGauntlet || ev.Result.Shooter != "P1" {
			t.Fatalf("seed %d: result %+v", seed, ev.Result)
		}
		dead := 0
		for _, tk := range w.Tanks {
			if !tk.Alive {
				dead++
			}
		}
		if dead != 1 || !hasFX(ev, FXSnap) {
			t.Fatalf("seed %d: %d tanks snapped, want exactly half of 2", seed, dead)
		}
		victims[ev.Result.Eliminated]++
	}
	if victims["P1"] < 60 || victims["P2"] < 60 {
		t.Errorf("victims over 200 snaps: %v; the user should be as likely as the opponent", victims)
	}
}

// Holden, Dec 2 (revised): the wall traps the opponent, 4 turrets pop up and
// spray it for 2 s, then the tank blows up. No instant kill, hearts don't help.
func TestWallTrapsThenBlowsUpAfterTheSpray(t *testing.T) {
	w := heartsWorld()
	place(w, "P1", 160, 270, 0)
	p2 := place(w, "P2", 700, 270, math.Pi)
	p2.Hearts = 6 // even a mega tank
	give(w, "P1", PowerWall)
	if !w.Use("P1") {
		t.Fatal("wall refused")
	}
	ev := w.Step(dt)
	if !hasFX(ev, FXCage) || len(w.Walls()) != 4 {
		t.Fatalf("cage: effects %+v, walls %d; want a cage of 4", ev.Effects, len(w.Walls()))
	}
	for _, e := range ev.Effects {
		if e.Kind == FXCage && (e.Target != "P2" || !near(e.Dur, w.Cfg.CageDelay+w.Cfg.CageSpray)) {
			t.Errorf("cage fx %+v, want target P2 and dur %.1f", e, w.Cfg.CageDelay+w.Cfg.CageSpray)
		}
	}
	// The caged tank cannot drive out, and is not hurt while it is sprayed.
	w.SetInput("P2", 1, 0)
	ev = stepFor(w, 2.3) // pop-up 0.5 s + spray 2 s = 2.5 s
	if ev.Result != nil || !p2.Alive || p2.Hearts != 6 {
		t.Fatalf("at 2.3 s: result %+v, alive %v, hearts %d; want still alive and unhurt", ev.Result, p2.Alive, p2.Hearts)
	}
	if math.Abs(p2.X-700) > 20 {
		t.Errorf("caged P2 drove to x=%v", p2.X)
	}
	if len(w.Shells) != 0 || len(ev.Bounces) != 0 {
		t.Errorf("turret bullets must be visual only: %d shells, %d bounces", len(w.Shells), len(ev.Bounces))
	}
	ev = stepFor(w, 0.3)
	want := Result{Winner: "P1", Shooter: "P1", Eliminated: "P2", Cause: CauseTurret}
	if ev.Result == nil || *ev.Result != want || !hasFX(ev, FXTankBoom) {
		t.Fatalf("after the spray: result %+v, boom %v; want P2 blown up", ev.Result, hasFX(ev, FXTankBoom))
	}
}

func TestWallNeedsAnOpponent(t *testing.T) {
	w := NewWorld(DefaultConfig(), Layout{Boxes: []Box{{X: 480, Y: 100, Length: 60, Width: 60}}})
	w.Rand = rand.New(rand.NewPCG(1, 2))
	w.Tank("P2").Alive = false // no opponent: nothing to cage
	give(w, "P1", PowerWall)
	if w.Use("P1") {
		t.Error("wall used with no live opponent")
	}
	if w.Tank("P1").Power != PowerWall {
		t.Error("a refused wall should stay held")
	}
	if len(w.Boxes) != 1 {
		t.Errorf("map props changed: %+v", w.Boxes)
	}
}

func TestCageComesDownIfItsTargetDiesFirst(t *testing.T) {
	w := NewWorld(DefaultConfig(), Layout{Boxes: []Box{{X: 480, Y: 100, Length: 60, Width: 60}}})
	w.Rand = rand.New(rand.NewPCG(1, 2))
	give(w, "P1", PowerWall)
	w.Use("P1")
	w.Step(dt)
	w.Tank("P2").Alive = false // e.g. knocked out by something else
	w.Step(dt)
	if len(w.Walls()) != 0 || len(w.Boxes) != 1 {
		t.Errorf("walls %+v, boxes %+v; want only the map's prop", w.Walls(), w.Boxes)
	}
}

func TestNukeWarnsThenWipesOutEveryoneElse(t *testing.T) {
	w := heartsWorld()
	p1, p2 := w.Tank("P1"), w.Tank("P2")
	p2.Hearts = 6
	give(w, "P1", PowerNuke)
	if !w.Use("P1") {
		t.Fatal("nuke refused")
	}
	ev := stepFor(w, 1.9)
	if !hasFX(ev, FXNuke) || ev.Result != nil {
		t.Fatalf("during the warning: nuke fx %v, result %+v; want the warning and no result yet", hasFX(ev, FXNuke), ev.Result)
	}
	ev = stepFor(w, 0.2)
	want := Result{Winner: "P1", Shooter: "P1", Eliminated: "P2", Cause: CauseNuke}
	if ev.Result == nil || *ev.Result != want || !hasFX(ev, FXNukeBlast) {
		t.Fatalf("after 2 s: result %+v, blast %v; want P2 wiped out", ev.Result, hasFX(ev, FXNukeBlast))
	}
	if !p1.Alive || p1.Hearts != 3 {
		t.Errorf("the user survives untouched: alive %v hearts %d", p1.Alive, p1.Hearts)
	}
}

func TestLaserRicochetsAndCostsAHeart(t *testing.T) {
	w := heartsWorld()
	place(w, "P1", 160, 100, -math.Pi/4) // aims up-right at the top wall
	p2 := place(w, "P2", 800, 270, math.Pi)
	give(w, "P1", PowerLaser)
	if !w.Use("P1") {
		t.Fatal("laser refused")
	}
	ev := w.Step(dt)
	var beam *Effect
	for i := range ev.Effects {
		if ev.Effects[i].Kind == FXLaser {
			beam = &ev.Effects[i]
		}
	}
	if beam == nil || len(beam.Points) < 3 {
		t.Fatalf("laser fx %+v, want a beam with at least one ricochet", beam)
	}
	if len(beam.Points) > 5 {
		t.Errorf("beam has %d points, want at most 3 bounces", len(beam.Points))
	}
	if len(ev.Bounces) != 0 {
		t.Errorf("a laser must not produce bounce rows, got %d", len(ev.Bounces))
	}
	_ = p2
	// Straight at P2: one heart.
	w = heartsWorld()
	place(w, "P1", 160, 270, 0)
	p2 = place(w, "P2", 600, 270, math.Pi)
	give(w, "P1", PowerLaser)
	w.Use("P1")
	ev = w.Step(dt)
	if p2.Hearts != 2 || !hasFX(ev, FXHurt) || ev.Result != nil {
		t.Fatalf("direct laser: hearts %d, result %+v; want 2 hearts left", p2.Hearts, ev.Result)
	}
}

func TestFreezeStopsOpponents(t *testing.T) {
	w := heartsWorld()
	p2 := w.Tank("P2")
	give(w, "P1", PowerFreeze)
	if !w.Use("P1") {
		t.Fatal("freeze refused")
	}
	w.SetInput("P2", 1, 1)
	x0, h0 := p2.X, p2.Heading
	stepFor(w, 1)
	if p2.X != x0 || p2.Heading != h0 {
		t.Errorf("frozen P2 moved: x %v→%v heading %v→%v", x0, p2.X, h0, p2.Heading)
	}
	if _, ok := w.Fire("P2"); ok {
		t.Error("frozen P2 fired")
	}
	if f := w.FrozenLeft(p2); f <= 1 || f > 1.5+eps {
		t.Errorf("frozen left = %v, want ~1.5", f)
	}
	stepFor(w, 1.6)
	if _, ok := w.Fire("P2"); !ok {
		t.Error("P2 still can't fire after 2.5 s")
	}
	if w.FrozenLeft(w.Tank("P1")) != 0 {
		t.Error("the user froze themself")
	}
}

func TestMineArmsThenBlowsUpAnOpponent(t *testing.T) {
	w := heartsWorld()
	place(w, "P1", 300, 270, 0)
	p2 := place(w, "P2", 700, 270, math.Pi)
	give(w, "P1", PowerMine)
	if !w.Use("P1") || len(w.Mines) != 1 {
		t.Fatalf("mine not dropped: %+v", w.Mines)
	}
	stepFor(w, 1)
	if len(w.Mines) != 1 {
		t.Fatal("the mine went off under its own owner")
	}
	p2.X, p2.Y = w.Mines[0].X+20, w.Mines[0].Y // drive onto it
	ev := w.Step(dt)
	if !hasFX(ev, FXExplosion) || len(w.Mines) != 0 || p2.Hearts != 2 {
		t.Fatalf("mine: explosion %v, mines %d, hearts %d; want it to blow and cost a heart",
			hasFX(ev, FXExplosion), len(w.Mines), p2.Hearts)
	}
}
