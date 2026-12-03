package game

import (
	"math"
	"testing"
)

func place(w *World, id string, x, y, heading float64) *Tank {
	t := w.Tank(id)
	t.X, t.Y, t.Heading = x, y, heading
	return t
}

func stepN(w *World, n int) Events {
	var all Events
	for i := 0; i < n; i++ {
		ev := w.Step(dt)
		all.Bounces = append(all.Bounces, ev.Bounces...)
		all.Hits = append(all.Hits, ev.Hits...)
		all.Effects = append(all.Effects, ev.Effects...)
		if ev.Result != nil {
			all.Result = ev.Result
		}
	}
	return all
}

func TestDriving(t *testing.T) {
	tests := []struct {
		name        string
		x, y, head  float64
		drive, turn int
		steps       int
		wantX       float64
		wantY       float64
		wantHead    float64
	}{
		{"forward 1 s", 160, 270, 0, 1, 0, 60, 300, 270, 0},
		{"reverse 1 s", 160, 270, 0, -1, 0, 60, 20, 270, 0},
		{"turn clockwise only", 160, 270, 0, 0, 1, 60, 160, 270, 2.6},
		{"turn counter-clockwise only", 160, 270, 0, 0, -1, 60, 160, 270, -2.6},
		{"drive down (+y)", 160, 270, math.Pi / 2, 1, 0, 30, 160, 340, math.Pi / 2},
		{"stopped", 160, 270, 1, 0, 0, 60, 160, 270, 1},
		{"clamped at left wall by radius", 160, 270, math.Pi, 1, 0, 120, 18, 270, math.Pi},
		{"clamped at top wall by radius", 160, 270, -math.Pi / 2, 1, 0, 120, 160, 18, -math.Pi / 2},
		{"clamped at right wall reversing", 900, 100, math.Pi, -1, 0, 60, 942, 100, math.Pi},
		{"clamped at bottom wall", 500, 500, math.Pi / 2, 1, 0, 60, 500, 522, math.Pi / 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := emptyWorld()
			p1 := place(w, "P1", tt.x, tt.y, tt.head)
			w.SetInput("P1", tt.drive, tt.turn)
			stepN(w, tt.steps)
			if math.Abs(p1.X-tt.wantX) > 1e-6 || math.Abs(p1.Y-tt.wantY) > 1e-6 || math.Abs(p1.Heading-tt.wantHead) > 1e-6 {
				t.Errorf("P1 = (%.4f, %.4f, %.4f), want (%.4f, %.4f, %.4f)",
					p1.X, p1.Y, p1.Heading, tt.wantX, tt.wantY, tt.wantHead)
			}
		})
	}
}

func TestTurnWhileMovingFollowsNewHeading(t *testing.T) {
	w := emptyWorld()
	p1 := w.Tank("P1")
	w.SetInput("P1", 1, 1)
	w.Step(dt)
	h := 2.6 * dt
	if !near(p1.Heading, h) || !near(p1.X, 160+math.Cos(h)*140*dt) || !near(p1.Y, 270+math.Sin(h)*140*dt) {
		t.Errorf("P1 = %+v", *p1)
	}
}

func TestSetInputClampsAndIgnoresUnknownOrDead(t *testing.T) {
	w := emptyWorld()
	w.SetInput("P1", 7, -3) // treated as drive 1, turn -1
	w.SetInput("P9", 1, 1)  // no such tank: ignored
	p2 := w.Tank("P2")
	p2.Alive = false
	w.SetInput("P2", 1, 1)
	w.Step(dt)
	p1 := w.Tank("P1")
	h := -2.6 * dt
	if !near(p1.Heading, h) || !near(p1.X, 160+math.Cos(h)*140*dt) {
		t.Errorf("P1 = %+v, want drive 1 turn -1", *p1)
	}
	if p2.X != 800 || !near(p2.Heading, math.Pi) {
		t.Errorf("dead P2 moved: %+v", *p2)
	}
}

func TestShellTankContacts(t *testing.T) {
	// Contact distance is tank radius 18 + shell radius 5 = 23. P2 sits at
	// (800, 270); P1 at (160, 270). One tick moves a shell 5.33 units.
	type shell struct {
		owner        string
		x, y, vx, vy float64
		bounced      bool
	}
	tests := []struct {
		name        string
		shells      []shell
		p1x         float64 // 0: leave P1 at its spawn
		wantHits    []Hit   // At is only checked to lie within the tick
		wantBounces int
		want        *Result
		wantP1Alive bool
		wantP2Alive bool
	}{
		{
			name:        "head-on hit on the opponent",
			shells:      []shell{{owner: "P1", x: 772, y: 270, vx: 320}},
			wantHits:    []Hit{{ShellID: 1, Shooter: "P1", Victim: "P2"}},
			want:        &Result{Winner: "P1", Shooter: "P1", Eliminated: "P2"},
			wantP1Alive: true,
		},
		{
			name:        "a shell can hit the opponent immediately",
			shells:      []shell{{owner: "P2", x: 183, y: 270, vx: -320}},
			wantHits:    []Hit{{ShellID: 1, Shooter: "P2", Victim: "P1"}},
			want:        &Result{Winner: "P2", Shooter: "P2", Eliminated: "P1"},
			wantP2Alive: true,
		},
		{
			name:        "shooter ignored before its first bounce",
			shells:      []shell{{owner: "P1", x: 160, y: 270, vx: 320}},
			wantP1Alive: true, wantP2Alive: true,
		},
		{
			name:        "shooter hit after a bounce in the same tick",
			shells:      []shell{{owner: "P1", x: 7, y: 270, vx: -320}},
			p1x:         31, // bounce at t=2/320 s, back at the tank 3 units later
			wantHits:    []Hit{{ShellID: 1, Shooter: "P1", Victim: "P1"}},
			wantBounces: 1,
			want:        &Result{Winner: "P2", Shooter: "P1", Eliminated: "P1"},
			wantP2Alive: true,
		},
		{
			name:        "glancing pass outside contact distance",
			shells:      []shell{{owner: "P1", x: 790, y: 246, vx: 320}},
			wantP1Alive: true, wantP2Alive: true,
		},
		{
			name:        "overlapping but moving away is not a hit",
			shells:      []shell{{owner: "P1", x: 810, y: 270, vx: 320}},
			wantP1Alive: true, wantP2Alive: true,
		},
		{
			name: "both tanks hit in the same tick is a draw",
			shells: []shell{
				{owner: "P1", x: 772, y: 270, vx: 320},  // hits P2 at 5/320 s
				{owner: "P2", x: 184, y: 270, vx: -320}, // hits P1 at 1/320 s
			},
			wantHits: []Hit{{ShellID: 1, Shooter: "P1", Victim: "P2"}, {ShellID: 2, Shooter: "P2", Victim: "P1"}},
			want:     &Result{},
		},
		{
			name: "two hits on one tank: the earlier contact is the shooter",
			shells: []shell{
				{owner: "P1", x: 772, y: 270, vx: 320},                 // P2 at 5/320 s
				{owner: "P2", x: 824, y: 270, vx: -320, bounced: true}, // its own, after a bounce: 1/320 s
			},
			wantHits: []Hit{
				{ShellID: 1, Shooter: "P1", Victim: "P2"},
				{ShellID: 2, Shooter: "P2", Victim: "P2"},
			},
			want:        &Result{Winner: "P1", Shooter: "P2", Eliminated: "P2"},
			wantP1Alive: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := emptyWorld()
			if tt.p1x != 0 {
				place(w, "P1", tt.p1x, 270, 0)
			}
			for _, s := range tt.shells {
				w.AddShell(s.owner, s.x, s.y, s.vx, s.vy).Bounced = s.bounced
			}
			ev := w.Step(dt)
			if len(ev.Bounces) != tt.wantBounces {
				t.Errorf("bounces = %+v, want %d", ev.Bounces, tt.wantBounces)
			}
			if len(ev.Hits) != len(tt.wantHits) {
				t.Fatalf("hits = %+v, want %+v", ev.Hits, tt.wantHits)
			}
			for i, h := range ev.Hits {
				wh := tt.wantHits[i]
				if h.ShellID != wh.ShellID || h.Shooter != wh.Shooter || h.Victim != wh.Victim || h.At < 0 || h.At > dt {
					t.Errorf("hit %d = %+v, want %+v (At within the tick)", i, h, wh)
				}
			}
			switch {
			case tt.want == nil && ev.Result != nil:
				t.Errorf("Result = %+v, want none", ev.Result)
			case tt.want != nil && (ev.Result == nil || *ev.Result != *tt.want):
				t.Errorf("Result = %+v, want %+v", ev.Result, tt.want)
			}
			if w.Over() != (tt.want != nil) {
				t.Errorf("Over() = %v", w.Over())
			}
			if a := w.Tank("P1").Alive; a != tt.wantP1Alive {
				t.Errorf("P1 alive = %v, want %v", a, tt.wantP1Alive)
			}
			if a := w.Tank("P2").Alive; a != tt.wantP2Alive {
				t.Errorf("P2 alive = %v, want %v", a, tt.wantP2Alive)
			}
			for _, s := range w.Shells {
				for _, h := range ev.Hits {
					if s.ID == h.ShellID {
						t.Errorf("shell %d still live after hitting", s.ID)
					}
				}
			}
		})
	}
}

// Plan §6 "Self-knockout": fire straight at a wall and stay in the return path.
func TestSelfKnockoutBothSeats(t *testing.T) {
	tests := []struct {
		shooter, other string
		x, heading     float64
	}{
		{"P1", "P2", 100, math.Pi}, // faces the left wall
		{"P2", "P1", 860, 0},       // faces the right wall
	}
	for _, tt := range tests {
		t.Run(tt.shooter, func(t *testing.T) {
			w := emptyWorld()
			place(w, tt.shooter, tt.x, 270, tt.heading)
			if _, ok := w.Fire(tt.shooter); !ok {
				t.Fatal("Fire refused")
			}
			ev := stepN(w, 60)
			if len(ev.Bounces) != 1 {
				t.Errorf("bounces = %d, want 1", len(ev.Bounces))
			}
			want := Result{Winner: tt.other, Shooter: tt.shooter, Eliminated: tt.shooter}
			if ev.Result == nil || *ev.Result != want {
				t.Fatalf("Result = %+v, want %+v", ev.Result, want)
			}
		})
	}
}

func TestHitsInDifferentTicksEarlierWinsAndWorldFreezes(t *testing.T) {
	w := emptyWorld()
	w.AddShell("P1", 772, 270, 320, 0)  // hits P2 in tick 1
	w.AddShell("P2", 195, 270, -320, 0) // would reach P1 in a later tick
	w.SetInput("P1", 1, 0)
	ev := w.Step(dt)
	want := Result{Winner: "P1", Shooter: "P1", Eliminated: "P2"}
	if ev.Result == nil || *ev.Result != want {
		t.Fatalf("Result = %+v, want %+v", ev.Result, want)
	}
	x := w.Tank("P1").X
	if ev := w.Step(dt); len(ev.Bounces)+len(ev.Hits) != 0 || ev.Result != nil {
		t.Errorf("Step after the round ended produced %+v", ev)
	}
	if !w.Tank("P1").Alive || w.Tank("P1").X != x {
		t.Error("world changed after the round ended")
	}
	if _, ok := w.Fire("P1"); ok {
		t.Error("Fire accepted after the round ended")
	}
}

// Tanks block each other (Henry, Dec 1): centers never get closer than two
// tank radii (36). Checked after every step, not just at the end.
func TestTanksCannotDriveThroughEachOther(t *testing.T) {
	const touch = 36.0
	tests := []struct {
		name             string
		p1x, p1y, p1h    float64
		p2x, p2y, p2h    float64
		p1drive, p2drive int
		steps            int
		check            func(t *testing.T, p1, p2 *Tank)
	}{
		{
			name: "head-on into a parked tank stops at contact",
			p1x:  400, p1y: 270, p1h: 0, p2x: 440, p2y: 270, p2h: 0,
			p1drive: 1, steps: 60,
			check: func(t *testing.T, p1, p2 *Tank) {
				if !near(p1.X, 404) || !near(p1.Y, 270) || p2.X != 440 || p2.Y != 270 {
					t.Errorf("P1 (%.3f, %.3f), P2 (%.3f, %.3f); want P1 stopped at x=404 and P2 not pushed",
						p1.X, p1.Y, p2.X, p2.Y)
				}
			},
		},
		{
			name: "both driving at each other stop touching",
			p1x:  400, p1y: 270, p1h: 0, p2x: 480, p2y: 270, p2h: math.Pi,
			p1drive: 1, p2drive: 1, steps: 60,
			check: func(t *testing.T, p1, p2 *Tank) {
				if d := math.Hypot(p2.X-p1.X, p2.Y-p1.Y); !near(d, touch) {
					t.Errorf("final distance %.6f, want touching (36)", d)
				}
			},
		},
		{
			name: "an off-center hit slides around the other tank",
			p1x:  400, p1y: 270, p1h: 0, p2x: 450, p2y: 280, p2h: 0,
			p1drive: 1, steps: 120,
			check: func(t *testing.T, p1, p2 *Tank) {
				if p1.X <= 450 {
					t.Errorf("P1 stuck at x=%.3f, want it to have slid past P2", p1.X)
				}
			},
		},
		{
			name: "reversing into a tank is blocked too",
			p1x:  500, p1y: 270, p1h: 0, p2x: 460, p2y: 270, p2h: 0,
			p1drive: -1, steps: 30,
			check: func(t *testing.T, p1, p2 *Tank) {
				if !near(p1.X, 496) {
					t.Errorf("P1 x = %.3f, want 496", p1.X)
				}
			},
		},
		{
			name: "turning in place next to a tank is allowed",
			p1x:  400, p1y: 270, p1h: 0, p2x: 436, p2y: 270, p2h: 0,
			steps: 30,
			check: func(t *testing.T, p1, p2 *Tank) {
				if p1.X != 400 || p1.Y != 270 || near(p1.Heading, 0) {
					t.Errorf("P1 = %+v, want it turned in place", *p1)
				}
			},
		},
		{
			name: "a move landing exactly on the other center is refused",
			// P2 sits exactly one tick's drive ahead of an overlapping P1, so
			// the push-out direction is undefined.
			p1x: 400, p1y: 270, p1h: 0, p2x: 400 + 140*dt, p2y: 270, p2h: 0,
			p1drive: 1, steps: 1,
			check: func(t *testing.T, p1, p2 *Tank) {
				if p1.X != 400 || p1.Y != 270 {
					t.Errorf("P1 = (%.3f, %.3f), want it to stay put", p1.X, p1.Y)
				}
			},
		},
		{
			name: "pinned against a wall stays put rather than overlap or leave the arena",
			// An overlap that can only resolve by leaving the arena (not
			// reachable by driving, but the guard must hold).
			p1x: 18, p1y: 270, p1h: 0, p2x: 40, p2y: 270, p2h: 0,
			p1drive: 1, steps: 1,
			check: func(t *testing.T, p1, p2 *Tank) {
				if p1.X != 18 || p2.X != 40 {
					t.Errorf("P1 x = %.3f, P2 x = %.3f, want both unchanged", p1.X, p2.X)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := emptyWorld()
			p1 := place(w, "P1", tt.p1x, tt.p1y, tt.p1h)
			p2 := place(w, "P2", tt.p2x, tt.p2y, tt.p2h)
			turn := 0
			if tt.p1drive == 0 && tt.p2drive == 0 {
				turn = 1
			}
			w.SetInput("P1", tt.p1drive, turn)
			w.SetInput("P2", tt.p2drive, 0)
			startOverlap := math.Hypot(p2.X-p1.X, p2.Y-p1.Y) < touch
			for i := 0; i < tt.steps; i++ {
				w.Step(dt)
				if d := math.Hypot(p2.X-p1.X, p2.Y-p1.Y); !startOverlap && d < touch-1e-9 {
					t.Fatalf("step %d: tanks overlap, distance %.6f", i+1, d)
				}
			}
			tt.check(t, p1, p2)
		})
	}
}

// Review finding 8: Step runs 60 times a second; a tick without hits or
// bounces should not allocate.
func TestStepWithoutEventsDoesNotAllocate(t *testing.T) {
	w := emptyWorld()
	w.AddShell("P1", 480, 100, 0, 0) // parked: never bounces, expires after 4 s
	w.SetInput("P1", 1, 1)
	if n := testing.AllocsPerRun(100, func() { w.Step(dt) }); n != 0 {
		t.Errorf("Step allocated %.0f times per call, want 0", n)
	}
}
