package scene

import (
	"image"
	"math"
)

type hit struct {
	t       float64
	x, y, z int
	b       block
	normal  vec
	axis    int
	u, v    float64
	colour  vec
}

// trace walks a ray through the grid until it meets something visible.
func (w *world) trace(o, d vec, from, limit float64) (hit, bool) {
	const huge = 1e30
	// Skip to the grid when starting outside it.
	t0, t1 := from, limit
	for _, a := range [3][3]float64{{o.x, d.x, sizeX}, {o.y, d.y, float64(w.top)}, {o.z, d.z, sizeZ}} {
		if a[1] == 0 {
			if a[0] < 0 || a[0] >= a[2] {
				return hit{}, false
			}
			continue
		}
		n, f := -a[0]/a[1], (a[2]-a[0])/a[1]
		t0, t1 = max(t0, min(n, f)), min(t1, max(n, f))
	}
	if t0 >= t1 {
		return hit{}, false
	}
	p := o.add(d.scale(t0 + 1e-6))
	x, y, z := int(math.Floor(p.x)), int(math.Floor(p.y)), int(math.Floor(p.z))
	axisStep := func(o, d float64, c int) (step int, next, delta float64) {
		switch {
		case d > 0:
			return 1, (float64(c+1) - o) / d, 1 / d
		case d < 0:
			return -1, (float64(c) - o) / d, -1 / d
		}
		return 0, huge, huge
	}
	sx, tx, dx := axisStep(o.x, d.x, x)
	sy, ty, dy := axisStep(o.y, d.y, y)
	sz, tz, dz := axisStep(o.z, d.z, z)
	t, axis := t0, 1
	if !inside(x, y, z) {
		return hit{}, false
	}
	at, row, tops, top := z*sizeX+x, sz*sizeX, &w.tops, w.top
	for t < t1 {
		// Most steps go through air, and the heights are quicker to reach than the blocks.
		if y >= int(tops[at]) {
		} else if b := w.cells[at*sizeY+y]; b != air {
			h := hit{t: t, x: x, y: y, z: z, b: b, axis: axis}
			if b.model() {
				if w.small(&h, o, d, t, min(tx, ty, tz)) {
					return h, true
				}
			} else {
				q := o.add(d.scale(t))
				fx, fy, fz := q.x-float64(x), q.y-float64(y), q.z-float64(z)
				switch axis {
				case 0:
					h.normal, h.u, h.v = vec{-float64(sx), 0, 0}, fz, fy
				case 1:
					h.normal, h.u, h.v = vec{0, -float64(sy), 0}, fx, fz
				default:
					h.normal, h.u, h.v = vec{0, 0, -float64(sz)}, fx, fy
				}
				h.u, h.v = min(max(h.u, 0), 0.9999), min(max(h.v, 0), 0.9999)
				var ok bool
				if h.colour, ok = texel(b, axis != 1, h.u, h.v, x, y, z, t); ok {
					return h, true
				}
			}
		}
		switch {
		case tx <= ty && tx <= tz:
			t, axis = tx, 0
			x, tx, at = x+sx, tx+dx, at+sx
			if uint(x) >= sizeX {
				return hit{}, false
			}
		case ty <= tz:
			t, axis = ty, 1
			y, ty = y+sy, ty+dy
			if uint(y) >= uint(top) {
				return hit{}, false
			}
		default:
			t, axis = tz, 2
			z, tz, at = z+sz, tz+dz, at+row
			if uint(z) >= sizeZ {
				return hit{}, false
			}
		}
	}
	return hit{}, false
}

// small looks for the ray's first voxel inside a plant model.
func (w *world) small(h *hit, o, d vec, from, to float64) bool {
	m := models[h.b]
	mirror := hash(h.x, h.y, h.z, 4) < 0.5
	base := vec{float64(h.x), float64(h.y), float64(h.z)}
	step := 1.0 / 32
	for t := from + step/2; t < to; t += step {
		p := o.add(d.scale(t))
		i, j, k := int((p.x-base.x)*16)&15, int((p.y-base.y)*16)&15, int((p.z-base.z)*16)&15
		if mirror {
			i, k = k, 15-i
		}
		if c := m[i][j][k]; c > 0 {
			h.t = t
			h.colour = tint[h.b][c-1].scale(0.55 + 0.6*float64(j)/15 + 0.2*hash(h.x, 0, h.z, 6))
			h.normal = vec{(float64(i) - 7.5) / 12, 1, (float64(k) - 7.5) / 12}.unit()
			return true
		}
	}
	return false
}

// occlusion darkens corners where blocks meet.
func (w *world) occlusion(h *hit) float64 {
	nx, ny, nz := int(h.normal.x), int(h.normal.y), int(h.normal.z)
	open := func(a, b int) float64 {
		x, y, z := h.x+nx, h.y+ny, h.z+nz
		switch h.axis {
		case 0:
			z, y = z+a, y+b
		case 1:
			x, z = x+a, z+b
		default:
			x, y = x+a, y+b
		}
		if w.at(x, y, z).solid() {
			return 0
		}
		return 1
	}
	corner := func(a, b int) float64 {
		s1, s2 := open(a, 0), open(0, b)
		if s1+s2 == 0 {
			return 0.4
		}
		return 0.4 + 0.2*(s1+s2+open(a, b))
	}
	u, v := h.u, h.v
	return (corner(-1, -1)*(1-u)+corner(1, -1)*u)*(1-v) + (corner(-1, 1)*(1-u)+corner(1, 1)*u)*v
}

type painter struct {
	*world
	*Scene
	right, up vec // axes of the square sun
}

func newPainter(w *world, s *Scene) *painter {
	right := s.sun.cross(vec{0, 1, 0}).unit()
	return &painter{world: w, Scene: s, right: right, up: right.cross(s.sun)}
}

// star tells whether there is a star that way, and how bright.
func (p *painter) star(d vec) (float64, bool) {
	if p.stars <= 0 || d.y <= -0.3 {
		return 0, false
	}
	const n = 260
	m := max(math.Abs(d.x), math.Abs(d.y), math.Abs(d.z))
	x, y, z := int(math.Floor(d.x/m*n)), int(math.Floor(d.y/m*n)), int(math.Floor(d.z/m*n))
	r := hash(x, y, z, 11)
	return r, r < 0.0022
}

func (p *painter) sky(o, d vec) vec {
	c := mix(p.horizon, p.zenith, math.Pow(clamp(d.y), 0.55))
	if d.y < 0 {
		c = mix(p.horizon, p.below, clamp(-d.y*4))
	}
	if r, ok := p.star(d); ok {
		c = c.add(vec{1, 0.95, 0.9}.scale(p.stars * (0.3 + r*500) * clamp(d.y*3+0.5)))
	}
	if p.aurora > 0 && d.y > 0.04 {
		const steps = 24
		start := hash(int(d.x*1e5), int(d.y*1e5), 0, 13) // hides the gaps between steps
		for i := range steps {
			h := (float64(i) + start) / steps
			q := d.scale((70 + 60*h) / d.y)
			wave := noise(q.x/70+0.4*noise(q.z/50, 2, 3), q.z/260, 31)
			band := power(clamp(1-math.Abs(wave-0.5)*7), 3) * (0.4 + 0.6*noise(q.x/9, q.z/40, 5))
			glow := mix(hex(0x3dffa8), hex(0xa050ff), h).scale(band * (1 - h) * 0.2 * smooth(0.04, 0.2, d.y))
			c = c.add(glow)
		}
	}
	if s := d.dot(p.sun); s > 0 {
		glow := power(s, 6)*0.10 + power(s, 60)*0.22
		c = c.add(p.sunColour.scale(glow * clamp(p.sunSize*20)))
		if a, b := math.Abs(d.dot(p.right)), math.Abs(d.dot(p.up)); a < p.sunSize && b < p.sunSize {
			c = p.sunColour.scale(1.5).add(vec{0.7, 0.7, 0.7})
		}
	}
	if p.clouds > 0 && d.y > 0.015 {
		const steps = 12
		for i := range steps {
			q := o.add(d.scale((94 + float64(i)*0.55 - o.y) / d.y))
			if noise(math.Floor(q.x/9)/3.1, math.Floor(q.z/9)/2.2, p.seed+60) > p.clouds {
				lit := mix(p.skyLight.scale(1.1), p.sunColour.scale(0.42).add(p.skyLight.scale(0.5)), float64(i)/steps*0.8+0.2)
				clear := 1 - 0.85*smooth(0.975, 0.998, d.dot(p.sun)) // never hide the sun
				return mix(c, lit, 0.88*clear*smooth(0.015, 0.14, d.y))
			}
		}
	}
	return c
}

// dyed applies the mood's colour to a block.
func (p *painter) dyed(b block, c vec) vec {
	// The sides of grass are partly earth, which keeps its colour.
	if dye, ok := p.dye[b]; ok && (b != grass || c.y > c.x) {
		return c.mul(dye)
	}
	return c
}

// shade lights a hit. The result is also given as colour*by+plus, so that
// another texel of the same face can be lit without new rays.
func (p *painter) shade(o, d vec, h hit, mirror bool) (c, by, plus vec) {
	at := o.add(d.scale(h.t))
	h.colour = p.dyed(h.b, h.colour)
	if h.b == water && h.normal.y > 0 {
		c = p.water(at, d, h, mirror)
	} else if g := h.b.glow(); g > 0 {
		c = h.colour.scale(g)
	} else {
		ao := 1.0
		if !h.b.model() {
			ao = p.occlusion(&h)
		}
		light := mix(p.bounce, p.skyLight, h.normal.y*0.5+0.5).scale(ao)
		if n := h.normal.dot(p.sun); n > 0 || h.b.cutout() || h.b.model() {
			if _, blocked := p.trace(at.add(h.normal.scale(0.01)), p.sun, 0, 90); !blocked {
				if h.b.cutout() || h.b.model() {
					n = 0.35 + 0.65*max(n, 0) // light passes through leaves
				}
				light = light.add(p.sunColour.scale(n))
			}
		}
		for _, l := range p.lights {
			v := l.at.add(at.scale(-1))
			if r := v.dot(v); r < l.reach*l.reach {
				fall := 1 - math.Sqrt(r)/l.reach
				light = light.add(l.colour.scale(fall * fall * (0.35 + 0.65*max(v.unit().dot(h.normal), 0))))
			}
		}
		by, c = light, h.colour.mul(light)
	}
	far := h.t / p.fog
	haze := 1 - decay(far*far*2.2)
	if h.b.glow() > 0 {
		haze *= 0.6
	}
	level := vec{d.x, max(d.y, 0.02), d.z}.unit()
	horizon := p.horizon
	if s := level.dot(p.sun); s > 0 {
		horizon = horizon.add(p.sunColour.scale(power(s, 6) * 0.1 * clamp(p.sunSize*20)))
	}
	return mix(c, horizon, haze), by.scale(1 - haze), horizon.scale(haze)
}

func (p *painter) water(at, d vec, h hit, mirror bool) vec {
	tx, tz := math.Floor(at.x*8), math.Floor(at.z*4)
	deep := p.deep.scale(0.75 + 0.35*noise(tx/9, tz/5, 12)).mul(p.skyLight.add(p.sunColour.scale(0.4)))
	if mirror {
		return deep
	}
	n := vec{(noise(tx/6, tz/3, 8) - 0.5) * 0.09, 1, (noise(tx/6, tz/3, 9) - 0.5) * 0.09}.unit()
	r := d.add(n.scale(-2 * d.dot(n)))
	r.y = math.Abs(r.y)
	o := at.add(vec{0, 0.01, 0})
	var back vec
	if hh, ok := p.trace(o, r, 0, 150); ok {
		back, _, _ = p.shade(o, r, hh, true)
	} else {
		back = p.sky(o, r)
	}
	f := 0.12 + 0.88*power(1-clamp(-d.dot(n)), 4)
	return mix(deep, back, f)
}

// Render draws a scene. The seed varies the terrain, the mood and the side the
// building is on, and samples is the number
// of rays per pixel where the picture needs them.
func Render(s *Scene, seed uint64, width, height, samples int) *image.RGBA {
	look, mirror := s.variant(seed)
	s = &look
	w := newWorld(seed)
	cam := s.build(w)
	w.measure()
	defer w.free()
	p := newPainter(w, s)

	buf := p.paint(cam, width, height, samples)
	bloom(buf, width, height)

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i, c := range buf {
		if s.swap != [3]int{} {
			from := [3]float64{c.x, c.y, c.z}
			c = vec{from[s.swap[0]], from[s.swap[1]], from[s.swap[2]]}
			grey := (c.x + c.y + c.z) / 3
			c = mix(c, vec{grey, grey, grey}, 0.25) // blue and green look stronger than red
		}
		if mirror {
			x := i % width
			i += width - 1 - 2*x
		}
		img.Pix[i*4] = tone(c.x * s.exposure)
		img.Pix[i*4+1] = tone(c.y * s.exposure)
		img.Pix[i*4+2] = tone(c.z * s.exposure)
		img.Pix[i*4+3] = 255
	}
	return img
}

// tone maps light to a display value with a soft shoulder.
func tone(x float64) uint8 {
	// A table by the leading bits of the number is within one step of the curve.
	i := int(math.Float32bits(float32(x))>>16) - toneFrom
	return tones[min(max(i, 0), len(tones)-1)]
}

const toneFrom = 0x3900 // 2^-13, which is still black; the table ends at 2^7

var tones = func() (t [20 << 7]uint8) {
	for i := range t {
		x := 0.8 * float64(math.Float32frombits(uint32(i+toneFrom)<<16|0x8000))
		x = x * (2.51*x + 0.03) / (x*(2.43*x+0.59) + 0.14)
		t[i] = uint8(math.Pow(clamp(x), 1/2.2)*255 + 0.5)
	}
	return
}()

// bloom lets bright areas spill light around them.
func bloom(buf []vec, width, height int) {
	const n = 8
	w, h := (width+n-1)/n, (height+n-1)/n
	low := make([]vec, w*h)
	for y := range height {
		for x := range width {
			c := buf[y*width+x]
			if m := max(c.x, c.y, c.z); m > 1.1 {
				i := y/n*w + x/n
				low[i] = low[i].add(c.scale((m - 1.1) / m / (n * n)))
			}
		}
	}
	radius := max(height/n/18, 1)
	for range 3 { // three box blurs come close to a Gaussian
		for _, vertical := range []bool{false, true} {
			out := make([]vec, len(low))
			for y := range h {
				for x := range w {
					var sum vec
					for k := -radius; k <= radius; k++ {
						i, j := x+k, y
						if vertical {
							i, j = x, y+k
						}
						sum = sum.add(low[min(max(j, 0), h-1)*w+min(max(i, 0), w-1)])
					}
					out[y*w+x] = sum.scale(1 / float64(2*radius+1))
				}
			}
			low = out
		}
	}
	for y := range height {
		for x := range width {
			fx, fy := max((float64(x)+0.5)/n-0.5, 0), max((float64(y)+0.5)/n-0.5, 0)
			i, j := min(int(fx), w-1), min(int(fy), h-1)
			i2, j2 := min(i+1, w-1), min(j+1, h-1)
			a := mix(low[j*w+i], low[j*w+i2], fx-float64(i))
			b := mix(low[j2*w+i], low[j2*w+i2], fx-float64(i))
			buf[y*width+x] = buf[y*width+x].add(mix(a, b, fy-float64(j)).scale(0.7))
		}
	}
}
