package game

import (
	"math"
	"testing"
)

const (
	dt  = 1.0 / 60
	eps = 1e-6
)

func near(a, b float64) bool { return math.Abs(a-b) < eps }

// oneHit is DefaultConfig with one heart, so a single hit still ends the round
// in the tests written for that rule. Hearts are tested in abilities_test.go.
func oneHit() Config {
	c := DefaultConfig()
	c.Hearts = 1
	return c
}

func emptyWorld() *World {
	w := NewWorld(oneHit(), Layout{})
	return w
}

func TestDefaultConfigMatchesProtocol(t *testing.T) {
	c := DefaultConfig()
	want := Config{Width: 960, Height: 540, TankRadius: 18, ShellRadius: 5, TankSpeed: 140,
		TurnRate: 2.6, ShellSpeed: 320, ShellLife: 10, FireCooldown: 0.4,
		// Holden, Dec 2: bursts, bounce limit and power-ups.
		BurstShots: 3, ReloadTime: 2, MaxBounces: 3,
		Hearts: 3, MegaHearts: 6,
		PickupRadius: 14, BoostFactor: 2, BoostTime: 6,
		SprayShells: 5, SpraySpread: 20 * math.Pi / 180,
		MissileSpeed: 260, BlastRadius: 70,
		CageDelay: 0.5, CageSpray: 2, NukeDelay: 2,
		LaserBounces: 3, LaserRange: 2400, FreezeTime: 2.5,
		MineArm: 0.5, MineTrigger: 30, MineBlast: 60}
	if c != want {
		t.Fatalf("DefaultConfig() = %+v, want %+v", c, want)
	}
}

func TestNewWorldSpawns(t *testing.T) {
	w := emptyWorld()
	p1, p2 := w.Tank("P1"), w.Tank("P2")
	if p1 == nil || p2 == nil {
		t.Fatal("missing tank")
	}
	if p1.X != 160 || p1.Y != 270 || p1.Heading != 0 || !p1.Alive {
		t.Errorf("P1 = %+v", *p1)
	}
	if p2.X != 800 || p2.Y != 270 || !near(p2.Heading, math.Pi) || !p2.Alive {
		t.Errorf("P2 = %+v", *p2)
	}
	if w.Tank("P3") != nil {
		t.Error("Tank(P3) should be nil")
	}
}

func TestStepWallBounces(t *testing.T) {
	const (
		W, H, r = 960.0, 540.0, 5.0
		v       = 320.0
		step    = v * dt // 5.333 units per tick
	)
	tests := []struct {
		name         string
		x, y, vx, vy float64
		want         []Bounce // ShellID/Owner checked separately
		endX, endY   float64
		endVX, endVY float64
	}{
		{
			name: "right wall", x: W - r - 1, y: 270, vx: v, vy: 0,
			want: []Bounce{{X: W - r, Y: 270, VX: -v, VY: 0}},
			endX: W - r - (step - 1), endY: 270, endVX: -v, endVY: 0,
		},
		{
			name: "left wall", x: r + 1, y: 100, vx: -v, vy: 0,
			want: []Bounce{{X: r, Y: 100, VX: v, VY: 0}},
			endX: r + (step - 1), endY: 100, endVX: v, endVY: 0,
		},
		{
			name: "top wall", x: 300, y: r + 2, vx: 0, vy: -v,
			want: []Bounce{{X: 300, Y: r, VX: 0, VY: v}},
			endX: 300, endY: r + (step - 2), endVX: 0, endVY: v,
		},
		{
			name: "bottom wall", x: 300, y: H - r - 2, vx: 0, vy: v,
			want: []Bounce{{X: 300, Y: H - r, VX: 0, VY: -v}},
			endX: 300, endY: H - r - (step - 2), endVX: 0, endVY: -v,
		},
		{
			name: "angled hit keeps tangential velocity", x: W - r - 1, y: 270, vx: v, vy: 100,
			want: []Bounce{{X: W - r, Y: 270 + 100.0/v, VX: -v, VY: 100}},
			endX: W - r - (step - 1), endY: 270 + 100*dt, endVX: -v, endVY: 100,
		},
		{
			name: "exact corner is one bounce reversing both", x: W - r - 1, y: H - r - 1, vx: v, vy: v,
			want: []Bounce{{X: W - r, Y: H - r, VX: -v, VY: -v}},
			endX: W - r - (step - 1), endY: H - r - (step - 1), endVX: -v, endVY: -v,
		},
		{
			name: "near corner is two bounces in order", x: W - r - 1, y: H - r - 2, vx: v, vy: v,
			want: []Bounce{
				{X: W - r, Y: H - r - 1, VX: -v, VY: v},
				{X: W - r - 1, Y: H - r, VX: -v, VY: -v},
			},
			endX: W - r - (step - 1), endY: H - r - (step - 2), endVX: -v, endVY: -v,
		},
		{
			name: "flush against wall moving into it bounces at once", x: W - r, y: 270, vx: v, vy: 0,
			want: []Bounce{{X: W - r, Y: 270, VX: -v, VY: 0}},
			endX: W - r - step, endY: 270, endVX: -v, endVY: 0,
		},
		{
			name: "touching wall but moving away is not a bounce", x: r, y: 270, vx: v, vy: 0,
			want: nil,
			endX: r + step, endY: 270, endVX: v, endVY: 0,
		},
		{
			name: "open space", x: 480, y: 270, vx: v, vy: 0,
			want: nil,
			endX: 480 + step, endY: 270, endVX: v, endVY: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := emptyWorld()
			s := w.AddShell("P1", tt.x, tt.y, tt.vx, tt.vy)
			got := w.Step(dt).Bounces
			if len(got) != len(tt.want) {
				t.Fatalf("Step() returned %d bounces %+v, want %d", len(got), got, len(tt.want))
			}
			for i, b := range got {
				wb := tt.want[i]
				if b.ShellID != s.ID || b.Owner != "P1" {
					t.Errorf("bounce %d ids = (%d,%s), want (%d,P1)", i, b.ShellID, b.Owner, s.ID)
				}
				if !near(b.X, wb.X) || !near(b.Y, wb.Y) || !near(b.VX, wb.VX) || !near(b.VY, wb.VY) {
					t.Errorf("bounce %d = %+v, want %+v", i, b, wb)
				}
			}
			if !near(s.X, tt.endX) || !near(s.Y, tt.endY) || !near(s.VX, tt.endVX) || !near(s.VY, tt.endVY) {
				t.Errorf("shell end = (%.4f,%.4f v %.1f,%.1f), want (%.4f,%.4f v %.1f,%.1f)",
					s.X, s.Y, s.VX, s.VY, tt.endX, tt.endY, tt.endVX, tt.endVY)
			}
			if s.Bounced != (len(tt.want) > 0) {
				t.Errorf("Bounced = %v", s.Bounced)
			}
		})
	}
}

func TestShellIDsIncrease(t *testing.T) {
	w := emptyWorld()
	a := w.AddShell("P1", 100, 100, 0, 0)
	b := w.AddShell("P2", 200, 200, 0, 0)
	if a.ID != 1 || b.ID != 2 {
		t.Fatalf("ids = %d,%d, want 1,2", a.ID, b.ID)
	}
}

func TestShellExpiresAfterLifetime(t *testing.T) {
	w := emptyWorld()
	w.AddShell("P1", 480, 270, 0, 0)
	for i := 0; i < 599; i++ { // 599/60 s < 10 s
		w.Step(dt)
	}
	if len(w.Shells) != 1 {
		t.Fatalf("shell removed early at t=%.3f", w.Time)
	}
	w.Step(dt) // t = 10 s
	if len(w.Shells) != 0 {
		t.Fatalf("shell alive at t=%.3f, want removed", w.Time)
	}
}

func TestFire(t *testing.T) {
	w := emptyWorld()
	s, ok := w.Fire("P1")
	if !ok {
		t.Fatal("first Fire refused")
	}
	// P1 at (160,270) heading 0: shell spawns just past the barrel, moving +x.
	d := 18.0 + 5 + 2
	if !near(s.X, 160+d) || !near(s.Y, 270) || !near(s.VX, 320) || !near(s.VY, 0) || s.Owner != "P1" {
		t.Errorf("shell = %+v", *s)
	}
	if _, ok := w.Fire("P1"); ok {
		t.Error("second Fire inside cooldown accepted")
	}
	for i := 0; i < 24; i++ { // 0.4 s
		w.Step(dt)
	}
	if _, ok := w.Fire("P1"); !ok {
		t.Error("Fire after cooldown refused")
	}
	if _, ok := w.Fire("P9"); ok {
		t.Error("Fire for unknown tank accepted")
	}
}

func TestFireFlushAgainstWallSpawnsInsideAndBounces(t *testing.T) {
	w := emptyWorld()
	p1 := w.Tank("P1")
	p1.X, p1.Y, p1.Heading = 18, 270, math.Pi // against the left wall, facing it
	s, ok := w.Fire("P1")
	if !ok {
		t.Fatal("Fire refused")
	}
	if s.X < 5 || s.X > 955 {
		t.Fatalf("shell spawned outside arena at x=%.3f", s.X)
	}
	ev := w.Step(dt)
	if len(ev.Bounces) != 1 || !near(ev.Bounces[0].X, 5) || ev.Bounces[0].VX <= 0 {
		t.Fatalf("bounces = %+v, want one at the left wall moving right", ev.Bounces)
	}
	// The clamped shell starts inside its own tank. After the bounce the
	// shooter is a valid target, so firing point-blank into a wall is an
	// immediate self-knockout (decided by Henry, Dec 1).
	want := &Result{Winner: "P2", Shooter: "P1", Eliminated: "P1"}
	if ev.Result == nil || *ev.Result != *want {
		t.Fatalf("Result = %+v, want %+v", ev.Result, want)
	}
}

func TestFireDeadTankRefused(t *testing.T) {
	w := emptyWorld()
	w.Tank("P2").Alive = false
	if _, ok := w.Fire("P2"); ok {
		t.Error("dead tank fired")
	}
}
