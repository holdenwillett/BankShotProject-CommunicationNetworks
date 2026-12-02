package game

import "math"

// Shell–prop contact. A shell of radius r touches an axis-aligned box when its
// center reaches the box grown by r: four flat faces offset by r, joined by
// quarter circles of radius r around the box's corners. Faces reflect one
// velocity component (like a wall); corners reflect about the circle's normal.
// Only contacts where the shell is moving into the surface count, so sliding
// along a face or grazing a corner tangentially is not a bounce.

// approachEps rejects contacts whose inward speed is only rounding noise.
const approachEps = 1e-9

// propContact is where a shell center first touches a prop.
type propContact struct {
	t      float64 // time until contact
	x, y   float64 // shell center at contact
	nx, ny float64 // outward unit normal of the prop surface there
}

// firstBoxContact finds the earliest prop contact for a center at (px, py)
// moving with (vx, vy), for a circle of radius r. ok is false when there is
// none ahead.
func (w *World) firstBoxContact(px, py, vx, vy, r float64) (propContact, bool) {
	best, found := propContact{t: math.Inf(1)}, false
	try := func(c propContact) {
		if c.t < best.t {
			best, found = c, true
		}
	}
	for _, b := range w.Boxes {
		x0, x1 := b.X-b.Length/2, b.X+b.Length/2
		y0, y1 := b.Y-b.Width/2, b.Y+b.Width/2

		// Faces: the shell must be on the outside of the face line, moving
		// toward it, and meet it within the face's extent.
		if vx > 0 && px <= x0-r+approachEps {
			t := math.Max(0, (x0-r-px)/vx)
			if y := py + vy*t; y >= y0 && y <= y1 {
				try(propContact{t: t, x: x0 - r, y: y, nx: -1})
			}
		}
		if vx < 0 && px >= x1+r-approachEps {
			t := math.Max(0, (x1+r-px)/vx)
			if y := py + vy*t; y >= y0 && y <= y1 {
				try(propContact{t: t, x: x1 + r, y: y, nx: 1})
			}
		}
		if vy > 0 && py <= y0-r+approachEps {
			t := math.Max(0, (y0-r-py)/vy)
			if x := px + vx*t; x >= x0 && x <= x1 {
				try(propContact{t: t, x: x, y: y0 - r, ny: -1})
			}
		}
		if vy < 0 && py >= y1+r-approachEps {
			t := math.Max(0, (y1+r-py)/vy)
			if x := px + vx*t; x >= x0 && x <= x1 {
				try(propContact{t: t, x: x, y: y1 + r, ny: 1})
			}
		}

		// Corners: quarter circles outside both face extents.
		for _, c := range [4][4]float64{{x0, y0, -1, -1}, {x1, y0, 1, -1}, {x0, y1, -1, 1}, {x1, y1, 1, 1}} {
			cx, cy, sx, sy := c[0], c[1], c[2], c[3]
			t, ok := contactTime(px-cx, py-cy, vx, vy, r)
			if !ok {
				continue
			}
			x, y := px+vx*t, py+vy*t
			if (x-cx)*sx < -approachEps || (y-cy)*sy < -approachEps {
				continue // within a face's extent: the face handles it
			}
			d := math.Hypot(x-cx, y-cy)
			if d == 0 {
				continue
			}
			nx, ny := (x-cx)/d, (y-cy)/d
			if vx*nx+vy*ny >= -approachEps*math.Hypot(vx, vy) {
				continue // tangent graze, not a bounce
			}
			try(propContact{t: t, x: x, y: y, nx: nx, ny: ny})
		}
	}
	return best, found
}

// reflect bounces (vx, vy) off a surface with unit normal (nx, ny) if it is
// moving into it.
func reflect(vx, vy, nx, ny float64) (float64, float64) {
	if dot := vx*nx + vy*ny; dot < 0 {
		return vx - 2*dot*nx, vy - 2*dot*ny
	}
	return vx, vy
}

// pushOutOfBox moves a circle of radius r at (x, y) out of b to touching
// distance, along the line from b's nearest point. ok is false when the center
// is inside b, where no direction is defined.
func pushOutOfBox(b Box, x, y, r float64) (float64, float64, bool) {
	qx, qy := nearestOnBox(b, x, y)
	d := math.Hypot(x-qx, y-qy)
	switch {
	case d >= r:
		return x, y, true
	case d == 0:
		return x, y, false
	default:
		return qx + (x-qx)/d*r, qy + (y-qy)/d*r, true
	}
}

func nearestOnBox(b Box, x, y float64) (float64, float64) {
	return clamp(x, b.X-b.Length/2, b.X+b.Length/2), clamp(y, b.Y-b.Width/2, b.Y+b.Width/2)
}

// fits reports whether tank t can stand at (x, y): inside the arena, not
// overlapping the other live tank, and clear of every prop.
func (w *World) fits(t *Tank, x, y float64) bool {
	const eps = 1e-9
	R := w.Cfg.TankRadius
	if x < R-eps || x > w.Cfg.Width-R+eps || y < R-eps || y > w.Cfg.Height-R+eps {
		return false
	}
	for _, o := range w.Tanks {
		if o != t && o.Alive && math.Hypot(x-o.X, y-o.Y) < 2*R-eps {
			return false
		}
	}
	for _, b := range w.Boxes {
		if qx, qy := nearestOnBox(b, x, y); math.Hypot(x-qx, y-qy) < R-eps {
			return false
		}
	}
	return true
}
