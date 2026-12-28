package scene

import "math"

// Each scene has a landmark on the right, clear of the interface's text.

var warm = hex(0xffa040).scale(3)

// site levels the ground for a building and returns the floor height.
func (w *world) site(x0, z0, x1, z1, height int) int {
	y := 0
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			y = max(y, w.ground(x, z))
		}
	}
	w.box(x0-1, y, z0-2, x1+1, y+height, z1+1, air)
	for x := x0 - 1; x <= x1+1; x++ {
		for z := z0 - 1; z <= z1+1; z++ {
			for g := y - 1; g > 0 && !w.at(x, g, z).solid(); g-- {
				w.set(x, g, z, stone)
			}
		}
	}
	return y
}

func (w *world) glow(x, y, z float64, reach float64) {
	w.lights = append(w.lights, light{vec{x, y, z}, warm, reach})
}

// house builds a small home facing the camera, with lit windows.
func (w *world) house(x, z int, wall, top block) int {
	y := w.site(x-4, z-1, x+5, z+8, 14)
	w.box(x-4, y, z, x+5, y+4, z+7, wall)
	for _, c := range [][2]int{{x - 4, z}, {x + 5, z}, {x - 4, z + 7}, {x + 5, z + 7}} {
		w.box(c[0], y, c[1], c[0], y+4, c[1], log)
	}
	w.box(x, y, z, x+1, y+2, z, log)
	for i := range 5 { // pitched roof, ridge running sideways
		w.box(x-5, y+5+i, z-1+i, x+6, y+5+i, z+8-i, top)
	}
	w.box(x+3, y+6, z+5, x+4, y+11, z+6, stone)
	for _, wx := range []int{x - 3, x - 2, x + 3, x + 4} {
		w.set(wx, y+2, z, window)
	}
	for _, wz := range []int{z + 2, z + 3, z + 5} {
		w.set(x-4, y+2, wz, window)
	}
	fx, fy, fz := float64(x), float64(y), float64(z)
	w.glow(fx-2, fy+2, fz-1.5, 9)
	w.glow(fx+4, fy+2, fz-1.5, 9)
	w.glow(fx-5.5, fy+2, fz+4, 9)
	return y
}

// hacienda is a house with an arcade and a bell tower.
func (w *world) hacienda(x, z int) {
	w.house(x, z, adobe, roof)
	y := w.site(x+8, z, x+14, z+6, 26)
	w.box(x+8, y, z, x+14, y+13, z+6, adobe)
	w.box(x+7, y+14, z-1, x+15, y+14, z+7, roof)
	w.box(x+9, y+15, z+1, x+13, y+19, z+5, adobe) // belfry
	w.box(x+10, y+15, z+1, x+12, y+18, z+5, air)
	w.box(x+9, y+15, z+2, x+13, y+18, z+4, air)
	w.lamp(x+11, y+17, z+3, lamp, warm, 10)
	for i := range 4 {
		w.box(x+8+i, y+20+i, z+i, x+14-i, y+20+i, z+6-i, roof)
	}
	w.box(x+10, y, z, x+12, y+3, z, log)
	w.box(x+11, y+8, z, x+11, y+9, z, window)
	w.box(x+8, y+8, z+3, x+8, y+9, z+3, window)
	w.glow(float64(x)+11, float64(y)+6, float64(z)-2, 9)
	for i := range 4 { // arcade to the left
		ax := x - 9 - i*4
		g := w.site(ax, z+2, ax+3, z+3, 7)
		w.box(ax, g, z+2, ax+3, g+5, z+3, adobe)
		w.box(ax, g+6, z+1, ax+3, g+6, z+4, roof)
		w.box(ax+1, g, z+2, ax+2, g+3, z+3, air)
	}
}

func (w *world) windmill(x, z int) {
	y := w.site(x-5, z, x+5, z+10, 34)
	cx, cz := float64(x), float64(z)+5
	for h := range 19 {
		r := 5.4 - float64(h)*0.13
		b := adobe
		if h < 4 {
			b = stone
		} else if h%7 == 4 {
			b = planks
		}
		for i := x - 6; i <= x+6; i++ {
			for k := z - 1; k <= z+11; k++ {
				if math.Hypot(float64(i)-cx, float64(k)-cz) <= r {
					w.set(i, y+h, k, b)
				}
			}
		}
	}
	for h := range 6 {
		r := 4.6 - float64(h)*0.8
		for i := x - 6; i <= x+6; i++ {
			for k := z - 1; k <= z+11; k++ {
				if math.Hypot(float64(i)-cx, float64(k)-cz) <= r {
					w.set(i, y+19+h, k, roof)
				}
			}
		}
	}
	w.box(x-1, y, z-1, x+1, y+3, z, log)
	w.box(x-1, y+8, z-1, x+1, y+10, z+1, window)
	w.glow(cx, float64(y)+9, float64(z)-3, 9)
	hub, fz := y+18, z-3
	w.box(x, hub, fz, x, hub, z+2, log)
	// Sails: a spar with cloth on its trailing side, turned to an X.
	for _, part := range []struct {
		b            block
		from, lo, hi float64
	}{{adobe, 4, 0.8, 3.4}, {log, 0, 0, 0.3}} {
		for a := range 4 {
			s, c := math.Sincos(math.Pi/4 + 0.2 + float64(a)*math.Pi/2)
			for d := part.from; d < 13; d += 0.3 {
				for o := part.lo; o <= part.hi; o += 0.3 {
					w.set(x+int(math.Round(c*d-s*o)), hub+int(math.Round(s*d+c*o)), fz, part.b)
				}
			}
		}
	}
}

func (w *world) pagoda(x, z int) {
	y := w.site(x-7, z-1, x+7, z+13, 38)
	w.box(x-7, y, z-1, x+7, y, z+13, stone)
	y++
	mid := z + 6
	for tier := range 4 {
		r := 5 - tier
		w.box(x-r, y, mid-r, x+r, y+3, mid+r, adobe)
		for _, dx := range []int{-r, r} {
			for _, dz := range []int{-r, r} {
				w.box(x+dx, y, mid+dz, x+dx, y+3, mid+dz, clayC)
			}
		}
		for i := -r + 1; i < r; i++ {
			if i%2 == 0 || tier > 1 {
				w.set(x+i, y+1, mid-r, window)
				w.set(x-r, y+1, mid+i, window)
			}
		}
		if tier == 0 {
			w.box(x-1, y, mid-r, x+1, y+2, mid-r, clayC)
		}
		w.glow(float64(x), float64(y)+1, float64(mid-r)-1.8, 8)
		e := r + 3
		w.box(x-e, y+4, mid-e, x+e, y+4, mid+e, roof)
		w.box(x-e+1, y+5, mid-e+1, x+e-1, y+5, mid+e-1, roof)
		for _, dx := range []int{-e, e} { // turned-up corners
			for _, dz := range []int{-e, e} {
				w.set(x+dx, y+5, mid+dz, roof)
				w.set(x+dx, y+3, mid+dz, lamp)
			}
		}
		y += 6
	}
	w.box(x-1, y, mid-1, x+1, y, mid+1, roof)
	w.box(x, y+1, mid, x, y+5, mid, lamp)
}

// gate is a tall red gateway standing in shallow water.
func (w *world) gate(x, z, water int) {
	for _, i := range []int{x - 4, x + 4} {
		w.box(i, 0, z, i, water+9, z, clayC)
		w.box(i, water, z, i, water, z, basalt)
	}
	w.box(x-5, water+6, z, x+5, water+6, z, clayC)
	w.box(x-6, water+9, z, x+6, water+9, z, clayC)
	w.box(x-7, water+10, z, x+7, water+10, z, basalt)
}

// fortress spans a gorge on arches, with a keep at one end.
func (w *world) fortress(x, z, base int) {
	deck := base + 15
	for i := x - 58; i <= x+40; i++ {
		w.box(i, deck, z, i, deck+1, z+7, basalt)
		if i%2 == 0 {
			w.set(i, deck+2, z, basalt)
			w.set(i, deck+2, z+7, basalt)
		}
		k := ((i-x)%16 + 16) % 16
		if k < 4 { // piers, widening into arches
			w.box(i, 0, z+1, i, deck, z+6, basalt)
		} else {
			d := min(k-4, 15-k)
			if d < 4 {
				w.box(i, deck-(4-d)*(4-d)/2, z+1, i, deck, z+6, basalt)
			}
		}
	}
	for _, t := range [][3]int{{x - 2, 9, 26}, {x + 12, 6, 17}} {
		tx, r, h := t[0], t[1]/2, t[2]
		w.box(tx-r, 0, z, tx+r, deck+h, z+2*r, basalt)
		w.box(tx-r-1, deck+h+1, z-1, tx+r+1, deck+h+2, z+2*r+1, basalt)
		for i := tx - r - 1; i <= tx+r+1; i += 2 {
			w.box(i, deck+h+3, z-1, i, deck+h+4, z-1, basalt)
		}
		w.glow(float64(tx), float64(deck)+3, float64(z)-7, 16)
		for y := deck + 5; y < deck+h-2; y += 6 {
			for _, i := range []int{tx - r/2 - 1, tx + r/2 + 1} {
				w.box(i, y, z, i, y+2, z, window)
			}
			w.glow(float64(tx), float64(y), float64(z)-3, 11)
		}
	}
	w.box(x-4, deck+2, z, x, deck+7, z, lava)
	w.glow(float64(x)-2, float64(deck)+4, float64(z)-3, 14)
}

// pier runs from a house towards the camera, with lamps on posts.
func (w *world) pier(x, z0, z1, y int) {
	w.box(x, y, z0, x+2, y, z1, planks)
	for z := z0; z <= z1; z += 6 {
		for _, i := range []int{x - 1, x + 3} {
			w.box(i, 0, z, i, y+2, z, log)
			w.lamp(i, y+3, z, lamp, warm, 9)
		}
	}
	w.box(x-7, y-1, z0+3, x-4, y-1, z0+11, planks) // a moored boat
	w.box(x-6, y-1, z0+4, x-5, y, z0+10, air)
	w.box(x-7, y, z0+4, x-7, y, z0+10, planks)
	w.box(x-4, y, z0+4, x-4, y, z0+10, planks)
}

// spire is a slender tower holding up a crystal.
func (w *world) spire(x, z int) {
	y := w.site(x-5, z, x+5, z+10, 44)
	mid := z + 5
	for h := range 21 {
		r := 4 - h/7
		b := pale
		if h%7 == 6 {
			b, r = violet, r+1
		}
		w.box(x-r, y+h, mid-r, x+r, y+h, mid+r, b)
		if b == pale && r > 1 { // cut corners make it look round
			for _, dx := range []int{-r, r} {
				w.set(x+dx, y+h, mid-r, air)
				w.set(x+dx, y+h, mid+r, air)
			}
		}
		if h%7 == 3 || h%7 == 4 {
			w.set(x, y+h, mid-r, window)
			w.set(x-r, y+h, mid, window)
			w.glow(float64(x), float64(y+h), float64(mid-r)-2, 8)
		}
	}
	w.box(x-1, y, mid-4, x+1, y+3, mid-4, basalt)
	for h := range 9 {
		r := min(h, 8-h) / 2
		w.box(x-r, y+22+h, mid-r, x+r, y+22+h, mid+r, crystal)
	}
	w.lights = append(w.lights, light{vec{float64(x), float64(y) + 25, float64(z) - 2}, hex(0xc070ff).scale(6), 24})
	for i := range 5 { // shards circling the top
		s, c := math.Sincos(float64(i) * 2 * math.Pi / 5)
		w.box(x+int(c*8), y+21+i%3, mid+int(s*8), x+int(c*8), y+23+i%3, mid+int(s*8), crystal)
	}
}
