package game

import (
	"math"
	"testing"
)

// The center-block prop from maps.json: x 420..540, y 210..330. With the
// 5-unit shell radius, a shell center touches its faces on x = 415 / 545 and
// y = 205 / 335, and its corners at distance 5 from (420,210) etc.
var centerBlock = Box{X: 480, Y: 270, Length: 120, Width: 120}

func propWorld(boxes ...Box) *World {
	return NewWorld(DefaultConfig(), Layout{Boxes: boxes})
}

func TestNewWorldUsesLayoutSpawns(t *testing.T) {
	w := NewWorld(DefaultConfig(), Layout{
		Spawns: []Spawn{{ID: "P1", X: 140, Y: 400, Heading: 0}, {ID: "P2", X: 820, Y: 140, Heading: math.Pi}},
		Boxes:  []Box{centerBlock},
	})
	p1, p2 := w.Tank("P1"), w.Tank("P2")
	if p1.X != 140 || p1.Y != 400 || p2.X != 820 || p2.Y != 140 || !near(p2.Heading, math.Pi) {
		t.Errorf("tanks at %+v and %+v", *p1, *p2)
	}
	if !p1.Alive || !p2.Alive || len(w.Boxes) != 1 {
		t.Errorf("world = %+v", w)
	}
	if def := NewWorld(DefaultConfig(), Layout{}); def.Tank("P1").X != 160 || def.Tank("P2").X != 800 || len(def.Boxes) != 0 {
		t.Error("an empty layout must give the default spawns and no props")
	}
}

func TestShellBouncesOffProps(t *testing.T) {
	const (
		v    = 320.0
		step = v * dt // 5.333
	)
	d := 1 / math.Sqrt2
	tests := []struct {
		name         string
		boxes        []Box
		x, y, vx, vy float64
		want         []Bounce // ShellID/Owner checked separately
		endX, endY   float64
		endVX, endVY float64
	}{
		{
			name: "left face", boxes: []Box{centerBlock}, x: 414, y: 270, vx: v,
			want: []Bounce{{X: 415, Y: 270, VX: -v}},
			endX: 415 - (step - 1), endY: 270, endVX: -v,
		},
		{
			name: "right face", boxes: []Box{centerBlock}, x: 546, y: 300, vx: -v,
			want: []Bounce{{X: 545, Y: 300, VX: v}},
			endX: 545 + (step - 1), endY: 300, endVX: v,
		},
		{
			name: "top face", boxes: []Box{centerBlock}, x: 480, y: 203, vy: v,
			want: []Bounce{{X: 480, Y: 205, VY: -v}},
			endX: 480, endY: 205 - (step - 2), endVY: -v,
		},
		{
			name: "bottom face", boxes: []Box{centerBlock}, x: 430, y: 337, vy: -v,
			want: []Bounce{{X: 430, Y: 335, VY: v}},
			endX: 430, endY: 335 + (step - 2), endVY: v,
		},
		{
			name: "angled face hit keeps the tangential velocity", boxes: []Box{centerBlock}, x: 414, y: 270, vx: v, vy: 100,
			want: []Bounce{{X: 415, Y: 270 + 100.0/v, VX: -v, VY: 100}},
			endX: 415 - (step - 1), endY: 270 + 100*dt, endVX: -v, endVY: 100,
		},
		{
			// Head-on into the top-left corner along the diagonal: the shell
			// touches the corner's rounded edge 5 from the corner and goes
			// straight back.
			name: "corner head-on reflects straight back", boxes: []Box{centerBlock},
			x: 420 - 7*d, y: 210 - 7*d, vx: v * d, vy: v * d,
			want: []Bounce{{X: 420 - 5*d, Y: 210 - 5*d, VX: -v * d, VY: -v * d}},
			endX: 420 - 5*d - (step-2)*d, endY: 210 - 5*d - (step-2)*d, endVX: -v * d, endVY: -v * d,
		},
		{
			// Moving +x at y = 207: 3 above the corner's height, so it meets the
			// rounded corner at (416, 207), normal (-0.8, -0.6).
			name: "glancing corner hit reflects about the corner normal", boxes: []Box{centerBlock},
			x: 413, y: 207, vx: v,
			want: []Bounce{{X: 416, Y: 207, VX: v - 2*v*0.64, VY: -2 * v * 0.48}},
			endX: 416 + (v-2*v*0.64)*(dt-3/v), endY: 207 - 2*v*0.48*(dt-3/v),
			endVX: v - 2*v*0.64, endVY: -2 * v * 0.48,
		},
		{
			name: "sliding along a face is not a bounce", boxes: []Box{centerBlock}, x: 470, y: 205, vx: v,
			endX: 470 + step, endY: 205, endVX: v,
		},
		{
			// y = 205 grazes the top-right corner's rounded edge tangentially.
			name: "tangent graze past a corner is not a bounce", boxes: []Box{centerBlock}, x: 538, y: 205, vx: v,
			endX: 538 + step, endY: 205, endVX: v,
		},
		{
			name: "touching a face while moving away is not a bounce", boxes: []Box{centerBlock}, x: 415, y: 270, vx: -v,
			endX: 415 - step, endY: 270, endVX: -v,
		},
		{
			// Left wall line x = 5 and a prop whose left face line is x = 8:
			// wall at 1.5/320 s, then the prop at 4.5/320 s, in one tick.
			name: "wall then prop in one tick, in order", boxes: []Box{{X: 23, Y: 270, Length: 20, Width: 100}},
			x: 6.5, y: 270, vx: -v,
			want: []Bounce{{X: 5, Y: 270, VX: v}, {X: 8, Y: 270, VX: -v}},
			endX: 8 - (step - 4.5), endY: 270, endVX: -v,
		},
		{
			// A prop flush against the left wall: its bottom face line y = 305
			// meets the wall line x = 5 in a concave crease.
			name:  "crease between a prop and a wall is one bounce reversing both",
			boxes: []Box{{X: 50, Y: 250, Length: 100, Width: 100}},
			x:     7, y: 307, vx: -v * d, vy: -v * d,
			want: []Bounce{{X: 5, Y: 305, VX: v * d, VY: v * d}},
			endX: 5 + (step-2*math.Sqrt2)*d, endY: 305 + (step-2*math.Sqrt2)*d, endVX: v * d, endVY: v * d,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := propWorld(tt.boxes...)
			s := w.AddShell("P1", tt.x, tt.y, tt.vx, tt.vy)
			got := w.Step(dt).Bounces
			if len(got) != len(tt.want) {
				t.Fatalf("bounces = %+v, want %d", got, len(tt.want))
			}
			for i, b := range got {
				wb := tt.want[i]
				if b.ShellID != s.ID || b.Owner != "P1" {
					t.Errorf("bounce %d ids = (%d,%s)", i, b.ShellID, b.Owner)
				}
				if !near(b.X, wb.X) || !near(b.Y, wb.Y) || !near(b.VX, wb.VX) || !near(b.VY, wb.VY) {
					t.Errorf("bounce %d = %+v, want %+v", i, b, wb)
				}
			}
			if !near(s.X, tt.endX) || !near(s.Y, tt.endY) || !near(s.VX, tt.endVX) || !near(s.VY, tt.endVY) {
				t.Errorf("shell end = (%.4f,%.4f v %.3f,%.3f), want (%.4f,%.4f v %.3f,%.3f)",
					s.X, s.Y, s.VX, s.VY, tt.endX, tt.endY, tt.endVX, tt.endVY)
			}
			if sp := math.Hypot(s.VX, s.VY); !near(sp, math.Hypot(tt.vx, tt.vy)) {
				t.Errorf("speed changed from %.3f to %.3f", math.Hypot(tt.vx, tt.vy), sp)
			}
		})
	}
}

// A shell must never end a step inside a prop, whatever the angle.
func TestShellNeverEntersAProp(t *testing.T) {
	for deg := 0; deg < 360; deg += 7 {
		a := float64(deg) * math.Pi / 180
		w := propWorld(centerBlock, Box{X: 480, Y: 60, Length: 220, Width: 26})
		s := w.AddShell("P1", 480+math.Cos(a)*150, 270+math.Sin(a)*150, -math.Cos(a+0.2)*320, -math.Sin(a+0.2)*320)
		for i := 0; i < 200 && len(w.Shells) > 0; i++ {
			w.Step(dt)
			for _, b := range w.Boxes {
				if insideBox(b, s.X, s.Y, w.Cfg.ShellRadius) {
					t.Fatalf("angle %d°, step %d: shell at (%.3f,%.3f) is inside prop %+v", deg, i, s.X, s.Y, b)
				}
			}
		}
	}
}

// insideBox reports whether a circle of radius r at (x, y) overlaps b by more
// than a rounding hair.
func insideBox(b Box, x, y, r float64) bool {
	qx := math.Max(b.X-b.Length/2, math.Min(x, b.X+b.Length/2))
	qy := math.Max(b.Y-b.Width/2, math.Min(y, b.Y+b.Width/2))
	return math.Hypot(x-qx, y-qy) < r-1e-6
}

func TestShellBouncesOffPropThenHitsTankInOneTick(t *testing.T) {
	w := propWorld(centerBlock)
	place(w, "P2", 390, 270, 0)        // P2's contact line for a shell is x = 413
	w.AddShell("P1", 414, 270, 320, 0) // prop face at 1/320 s, then P2 2 units later
	ev := w.Step(dt)
	want := Result{Winner: "P1", Shooter: "P1", Eliminated: "P2"}
	if len(ev.Bounces) != 1 || !near(ev.Bounces[0].X, 415) || ev.Result == nil || *ev.Result != want {
		t.Fatalf("events = %+v, want one bounce at x=415, then %+v", ev, want)
	}
}

// Firing with the barrel inside a prop follows the wall rule (Henry, Dec 1):
// the shell bounces off the prop at once and knocks out its shooter.
func TestFiringIntoAPropKnocksOutTheShooter(t *testing.T) {
	w := propWorld(centerBlock)
	place(w, "P1", 402, 270, 0) // touching the prop; barrel tip would be at 427, inside it
	s, ok := w.Fire("P1")
	if !ok {
		t.Fatal("Fire refused")
	}
	if insideBox(centerBlock, s.X, s.Y, w.Cfg.ShellRadius) {
		t.Fatalf("shell spawned inside the prop at (%.3f,%.3f)", s.X, s.Y)
	}
	ev := w.Step(dt)
	want := Result{Winner: "P2", Shooter: "P1", Eliminated: "P1"}
	if len(ev.Bounces) != 1 || !near(ev.Bounces[0].X, 415) || ev.Result == nil || *ev.Result != want {
		t.Fatalf("events = %+v, want a bounce at x=415 and %+v", ev, want)
	}
}

func TestFiringNearButNotIntoAPropIsNormal(t *testing.T) {
	w := propWorld(centerBlock)
	place(w, "P1", 300, 270, 0) // barrel tip at 325, far from the prop
	s, _ := w.Fire("P1")
	if !near(s.X, 325) || !near(s.Y, 270) {
		t.Errorf("shell at (%.3f,%.3f), want (325,270)", s.X, s.Y)
	}
}

func TestTanksAreBlockedByProps(t *testing.T) {
	const R = 18.0
	tests := []struct {
		name    string
		x, y, h float64
		drive   int
		steps   int
		check   func(t *testing.T, tk *Tank)
	}{
		{
			name: "head-on into a face stops at contact", x: 380, y: 270, h: 0, drive: 1, steps: 60,
			check: func(t *testing.T, tk *Tank) {
				if !near(tk.X, 420-R) || !near(tk.Y, 270) {
					t.Errorf("tank at (%.3f,%.3f), want (402,270)", tk.X, tk.Y)
				}
			},
		},
		{
			name: "reversing into a face is blocked too", x: 580, y: 300, h: 0, drive: -1, steps: 60,
			check: func(t *testing.T, tk *Tank) {
				if !near(tk.X, 540+R) {
					t.Errorf("tank x = %.3f, want 558", tk.X)
				}
			},
		},
		{
			// 60 steps at heading 0.4 move y by 140·sin(0.4) ≈ 54.5; the face
			// only cancels the x part, so the tank ends near y = 304.5.
			name: "an angled drive slides along the face", x: 380, y: 250, h: 0.4, drive: 1, steps: 60,
			check: func(t *testing.T, tk *Tank) {
				if !near(tk.X, 402) || tk.Y < 290 {
					t.Errorf("tank at (%.3f,%.3f), want x=402 and well down the face", tk.X, tk.Y)
				}
			},
		},
		{
			name: "a drive at the corner slides around it and along the top", x: 380, y: 200, h: 0, drive: 1, steps: 120,
			check: func(t *testing.T, tk *Tank) {
				if tk.X < 560 || tk.Y > 210-R+1e-6 {
					t.Errorf("tank at (%.3f,%.3f), want past the prop and above it", tk.X, tk.Y)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := propWorld(centerBlock)
			tk := place(w, "P1", tt.x, tt.y, tt.h)
			w.SetInput("P1", tt.drive, 0)
			for i := 0; i < tt.steps; i++ {
				w.Step(dt)
				if insideBox(centerBlock, tk.X, tk.Y, R) {
					t.Fatalf("step %d: tank at (%.3f,%.3f) overlaps the prop", i+1, tk.X, tk.Y)
				}
			}
			tt.check(t, tk)
		})
	}
}

// A tank driving into the corner between a prop and the other tank never ends
// up overlapping either.
func TestTankSqueezedBetweenPropAndTank(t *testing.T) {
	w := propWorld(centerBlock)
	p1 := place(w, "P1", 402, 270, 1.0) // touching the prop, heading down and into it
	p2 := place(w, "P2", 402, 306.5, 0) // just below P1
	w.SetInput("P1", 1, 0)
	for i := 0; i < 30; i++ {
		w.Step(dt)
		if insideBox(centerBlock, p1.X, p1.Y, 18) || math.Hypot(p1.X-p2.X, p1.Y-p2.Y) < 36-1e-6 {
			t.Fatalf("step %d: P1 at (%.3f,%.3f) overlaps the prop or P2", i+1, p1.X, p1.Y)
		}
	}
}

// Guard paths: states a validated map never produces, but the game must not
// make worse (no teleporting, no leaving the arena).
func TestTankBlockingGuards(t *testing.T) {
	tests := []struct {
		name  string
		box   Box
		x, y  float64
		wantX float64
	}{
		// Center inside the prop: no push-out direction exists.
		{"center inside a prop stays put", centerBlock, 480, 270, 480},
		// A prop 12 from the left wall: pushing the tank out of it would put
		// the tank through the wall.
		{"gap narrower than a tank stays put", Box{X: 80, Y: 100, Length: 100, Width: 60}, 18, 100, 18},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := propWorld(tt.box)
			tk := place(w, "P1", tt.x, tt.y, 0)
			w.SetInput("P1", 1, 0)
			w.Step(dt)
			if tk.X != tt.wantX || tk.Y != tt.y {
				t.Errorf("tank moved to (%.3f,%.3f), want it to stay at (%v,%v)", tk.X, tk.Y, tt.wantX, tt.y)
			}
		})
	}
}

func TestReflect(t *testing.T) {
	tests := []struct {
		name           string
		vx, vy, nx, ny float64
		wantVX, wantVY float64
	}{
		{"into a face flips that component", 3, 4, -1, 0, -3, 4},
		{"into a corner reflects about the normal", 320, 0, -0.8, -0.6, 320 - 409.6, -307.2},
		{"already moving away is unchanged", -3, 4, -1, 0, -3, 4},
		{"parallel is unchanged", 0, 4, -1, 0, 0, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vx, vy := reflect(tt.vx, tt.vy, tt.nx, tt.ny)
			if !near(vx, tt.wantVX) || !near(vy, tt.wantVY) {
				t.Errorf("reflect = (%v,%v), want (%v,%v)", vx, vy, tt.wantVX, tt.wantVY)
			}
		})
	}
}
