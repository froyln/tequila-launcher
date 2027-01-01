package scene

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// Rays are the main cost of a picture, so each pixel gets only the ones that
// would change it. Flat faces and smooth sky look the same with one ray, and
// the texels of a known face can be read without tracing at all.

const (
	toneStep   = 20   // colours this far apart are told apart
	planeStep  = 32   // the same for two different faces, whose texels differ anyway
	lightStep  = 0.25 // a change of light this large is the edge of a shadow
	depthShare = 0.7  // a ray may start this far towards the nearest neighbour
	skyStep    = 4    // sky this smooth is filled in from around
)

// pixel is what the first ray of a pixel found.
type pixel struct {
	by, plus vec     // the light on the face, see shade
	far      float32 // distance, or skyFar
	face     uint32  // the flat face that was hit, zero or thin for the rest
	seen     [3]uint8
	contrast uint8 // largest difference to a neighbour
	edge     bool  // whether it needs more rays of its own
}

const (
	skyFar = math.MaxFloat32
	thin   = 2 // the face of a plant model, which is not a flat one
)

// faceOf names the plane that a hit lies on.
func faceOf(h hit) uint32 {
	if h.b.model() {
		return thin
	}
	if h.b.glow() > 0 || h.b == water && h.normal.y > 0 {
		return 0
	}
	n := [3]float64{h.normal.x, h.normal.y, h.normal.z}[h.axis]
	plane, front := [3]int{h.x, h.y, h.z}[h.axis], uint32(0)
	if n > 0 {
		plane, front = plane+1, 1
	}
	return 1 | uint32(h.axis)<<8 | front<<10 | uint32(plane)<<11
}

// resample finds the texel that a ray meets on a known face.
func (p *painter) resample(o, d vec, face uint32) (vec, bool) {
	axis, front, plane := int(face>>8&3), int(face>>10&1), int(face>>11)
	from, dir := [3]float64{o.x, o.y, o.z}, [3]float64{d.x, d.y, d.z}
	t := (float64(plane) - from[axis]) / dir[axis]
	if !(t > 0 && t < 400) {
		return vec{}, false
	}
	var q [3]float64
	var c [3]int
	for k := range q {
		q[k] = from[k] + dir[k]*t
		c[k] = int(math.Floor(q[k]))
		q[k] -= float64(c[k])
	}
	c[axis] = plane - front
	b := p.at(c[0], c[1], c[2])
	if !b.solid() || b.glow() > 0 {
		return vec{}, false
	}
	next := c
	next[axis] += 2*front - 1
	// A plant there could be in the way, so that takes a ray.
	if p.at(next[0], next[1], next[2]) != air {
		return vec{}, false
	}
	u, v := q[0], q[1]
	switch axis {
	case 0:
		u = q[2]
	case 1:
		v = q[2]
	}
	colour, ok := texel(b, axis != 1, min(u, 0.9999), min(v, 0.9999), c[0], c[1], c[2], t)
	return p.dyed(b, colour), ok
}

// limit keeps single samples low, so tiny bright spots stay smooth.
func limit(c vec) vec { return vec{min(c.x, 5), min(c.y, 5), min(c.z, 5)} }

func apart(a, b [3]uint8, step int) bool {
	for k := range 3 {
		if d := int(a[k]) - int(b[k]); d > step || d < -step {
			return true
		}
	}
	return false
}

// rays gives the direction of sample i of a pixel.
func (cam camera) rays(width, height, samples int) func(x, y, i int) vec {
	sinY, cosY := math.Sincos(cam.yaw)
	sinP, cosP := math.Sincos(cam.pitch)
	forward := vec{sinY * cosP, sinP, cosY * cosP}
	right := vec{cosY, 0, -sinY}
	up := forward.cross(right)
	return func(x, y, i int) vec {
		jx := (float64(i) + 0.5) / float64(samples)
		jy := math.Mod(float64(i)*0.618034+0.5, 1)
		a := ((float64(x)+jx)/float64(width)*2 - 1) * cam.fov * float64(width) / float64(height)
		b := (1 - (float64(y)+jy)/float64(height)*2) * cam.fov
		return forward.add(right.scale(a)).add(up.scale(b)).unit()
	}
}

// paint returns the light that reaches every pixel.
func (p *painter) paint(cam camera, width, height, samples int) []vec {
	direction := cam.rays(width, height, samples)

	buf := make([]vec, width*height)
	first := make([]pixel, width*height)
	see := func(i int) {
		c := buf[i].scale(p.exposure)
		first[i].seen = [3]uint8{tone(c.x), tone(c.y), tone(c.z)}
	}
	shoot := func(i int, d vec, from float64) {
		px := &first[i]
		px.far = skyFar
		if h, ok := p.trace(cam.at, d, from, 400); ok {
			var c vec
			c, px.by, px.plus = p.shade(cam.at, d, h, false)
			buf[i] = limit(c)
			px.face, px.far = faceOf(h), float32(h.t)
		} else {
			buf[i] = limit(p.sky(cam.at, d))
		}
		see(i)
	}
	lit := func(a, b *pixel) bool {
		v := a.by.add(b.by.scale(-1))
		return max(math.Abs(v.x), math.Abs(v.y), math.Abs(v.z))*p.exposure > lightStep
	}
	// between fills a pixel from its four neighbours, if they agree.
	between := func(i int, d vec) bool {
		a, b, c, e := &first[i-1], &first[i+1], &first[i-width], &first[i+width]
		px := &first[i]
		near := min(a.far, b.far, c.far, e.far)
		if near == skyFar && p.stars == 0 {
			if apart(a.seen, b.seen, skyStep) || apart(a.seen, c.seen, skyStep) || apart(a.seen, e.seen, skyStep) {
				return false
			}
			px.far = skyFar
			buf[i] = buf[i-1].add(buf[i+1]).add(buf[i-width].add(buf[i+width])).scale(0.25)
		} else {
			if a.face <= thin || a.face != b.face || a.face != c.face || a.face != e.face || lit(a, b) || lit(a, c) || lit(a, e) {
				return false
			}
			colour, ok := p.resample(cam.at, d, a.face)
			if !ok {
				return false
			}
			px.face, px.far = a.face, near
			px.by = a.by.add(b.by).add(c.by.add(e.by)).scale(0.25)
			px.plus = a.plus.add(b.plus).add(c.plus.add(e.plus)).scale(0.25)
			buf[i] = limit(colour.mul(px.by).add(px.plus))
		}
		see(i)
		return true
	}

	// One ray for every other pixel, like the black squares of a chessboard,
	// then the white squares, which often need none.
	rows(height, func(y int) {
		for x := y & 1; x < width; x += 2 {
			shoot(y*width+x, direction(x, y, 0), 0)
		}
	})
	rows(height, func(y int) {
		for x := 1 - y&1; x < width; x += 2 {
			i, d, from := y*width+x, direction(x, y, 0), 0.0
			if x > 0 && y > 0 && x < width-1 && y < height-1 {
				if between(i, d) {
					continue
				}
				if near := min(first[i-1].far, first[i+1].far, first[i-width].far, first[i+width].far); near < skyFar {
					from = max(float64(near)*depthShare-2, 0)
				}
			}
			shoot(i, d, from)
		}
	})

	// Find the pixels that differ from their neighbours.
	compare := func(a, b *pixel) {
		for k := range 3 {
			d := int(a.seen[k]) - int(b.seen[k])
			a.contrast, b.contrast = max(a.contrast, uint8(max(d, -d))), max(b.contrast, uint8(max(d, -d)))
		}
		var edge bool
		switch {
		case a.face == thin || b.face == thin || (a.face == 0) != (b.face == 0):
			edge = true // plants are thinner than a pixel
		case a.face != b.face:
			edge = apart(a.seen, b.seen, planeStep)
		case a.face != 0:
			edge = lit(a, b) // texels differ from pixel to pixel anyway
		default:
			edge = apart(a.seen, b.seen, toneStep)
		}
		if edge {
			a.edge, b.edge = true, true
		}
	}
	for y := range height {
		for x := range width {
			i := y*width + x
			if x+1 < width {
				compare(&first[i], &first[i+1])
			}
			if y+1 < height {
				compare(&first[i], &first[i+width])
			}
		}
	}

	// Where neighbours differ only a little, one more ray is enough. Small
	// pictures have more detail in each pixel and need the third sooner.
	weak := 24
	if height >= 400 {
		weak = 40
	}
	rows(height, func(y int) {
		for x := range width {
			i := y*width + x
			px := &first[i]
			// A star can be smaller than a pixel, so the first ray may miss it.
			if p.stars > 0 && px.far == skyFar && !px.edge {
				for k := 1; k < samples; k++ {
					if _, ok := p.star(direction(x, y, k)); ok {
						px.edge, px.contrast = true, 255
					}
				}
			}
			flat := px.face > thin
			if !px.edge && !flat && px.face != thin {
				continue
			}
			// Nothing around is nearer, so the other rays can start close to it.
			near := px.far
			for v := max(y-1, 0); v <= min(y+1, height-1); v++ {
				for u := max(x-1, 0); u <= min(x+1, width-1); u++ {
					near = min(near, first[v*width+u].far)
				}
			}
			from := 0.0
			if near < skyFar {
				from = max(float64(near)*depthShare-2, 0)
			}
			sum, count := buf[i], 1
			for k := 1; k < samples; k++ {
				full := px.edge || px.face == thin
				if full && int(px.contrast) < weak && k != samples-1 {
					continue
				}
				count++
				d := direction(x, y, k)
				if !full {
					if colour, ok := p.resample(cam.at, d, px.face); ok {
						sum = sum.add(limit(colour.mul(px.by).add(px.plus)))
						continue
					}
				}
				var c vec
				if h, ok := p.trace(cam.at, d, from, 400); ok {
					c, _, _ = p.shade(cam.at, d, h, false)
				} else {
					c = p.sky(cam.at, d)
				}
				sum = sum.add(limit(c))
			}
			buf[i] = sum.scale(1 / float64(count))
		}
	})
	return buf
}

// rows runs f for every row, leaving half the cores to the window.
func rows(height int, f func(y int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range max(runtime.NumCPU()/2, 1) {
		wg.Go(func() {
			for {
				y := int(next.Add(1)) - 1
				if y >= height {
					return
				}
				f(y)
			}
		})
	}
	wg.Wait()
}
