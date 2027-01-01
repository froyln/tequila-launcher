//go:build linux || windows

package soft

import (
	"image"
	"math"
	"math/bits"
)

// mask is how much of each pixel a shape covers. Inside of a shape all is
// covered, so a row is a few spans rather than every pixel.
type mask struct {
	bounds image.Rectangle
	rows   []int32 // where the spans of each row start, and one more
	spans  []span
	cover  []uint8
	used   int // the frame that last needed it
}

// span is a run of pixels of one row. at is where their cover is, or -1 if all
// of them are fully covered.
type span struct{ from, to, at int32 }

func (m *mask) bytes() int { return len(m.rows)*4 + len(m.spans)*12 + len(m.cover) }

// row has the spans of row y, which is relative to the mask.
func (m *mask) row(y int) []span {
	if y -= m.bounds.Min.Y; y < 0 || y >= len(m.rows)-1 {
		return nil
	}
	return m.spans[m.rows[y]:m.rows[y+1]]
}

// fills reports whether every pixel of r is fully covered.
func (m *mask) fills(r image.Rectangle) bool {
	if !r.In(m.bounds) {
		return false
	}
next:
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for _, s := range m.row(y) {
			if s.at < 0 && int(s.from) <= r.Min.X && int(s.to) >= r.Max.X {
				continue next
			}
		}
		return false
	}
	return true
}

// The commands of a path: a number of the contour, and 36 bytes.
const (
	pathLine    = 1
	pathQuad    = 2
	pathCubic   = 3
	pathGap     = 11
	commandSize = 40
)

// far is how far from the window a shape is still exact.
const far = 1 << 14

// shape collects lines and turns them into a mask.
type shape struct {
	lines    [][2]vec
	min, max vec
	parts    []part
	heads    []int32
	sums     []float32
	touched  []uint64
}

// part is a piece of a line inside of one row.
type part struct {
	from, to, height float32
	next             int32
}

func (s *shape) reset() {
	s.lines = s.lines[:0]
	s.min, s.max = vec{math.MaxFloat32, math.MaxFloat32}, vec{-math.MaxFloat32, -math.MaxFloat32}
}

func (s *shape) line(a, b vec) {
	s.lines = append(s.lines, [2]vec{a, b})
	s.min.x, s.min.y = min(s.min.x, a.x, b.x), min(s.min.y, a.y, b.y)
	s.max.x, s.max.y = max(s.max.x, a.x, b.x), max(s.max.y, a.y, b.y)
}

// trace follows a path as straight lines.
func trace(path []byte, m affine, line func(contour uint32, a, b vec)) {
	curve := func(contour uint32, bend float32, a vec, at func(t float32) vec) {
		n := int(math.Sqrt(float64(bend)*4)) + 1 // which is off by a sixteenth of a pixel at most
		for i := 1; i <= n; i++ {
			b := at(float32(i) / float32(n))
			line(contour, a, b)
			a = b
		}
	}
	for ; len(path) >= commandSize; path = path[commandSize:] {
		contour, p := u32(path), path[8:]
		a, b := m.at(point(p)), m.at(point(p[8:]))
		switch u32(path[4:]) {
		case pathLine, pathGap:
			line(contour, a, b)
		case pathQuad:
			c := m.at(point(p[16:]))
			curve(contour, a.sub(b).add(c.sub(b)).length(), a, func(t float32) vec {
				return a.mix(b, t).mix(b.mix(c, t), t)
			})
		case pathCubic:
			c, d := m.at(point(p[16:])), m.at(point(p[24:]))
			bend := 3 * max(a.sub(b).add(c.sub(b)).length(), b.sub(c).add(d.sub(c)).length())
			curve(contour, bend, a, func(t float32) vec {
				ab, bc, cd := a.mix(b, t), b.mix(c, t), c.mix(d, t)
				return ab.mix(bc, t).mix(bc.mix(cd, t), t)
			})
		}
	}
}

// outline takes the inside of a path.
func (s *shape) outline(path []byte, m affine) {
	s.reset()
	trace(path, m, func(_ uint32, a, b vec) { s.line(a, b) })
}

// stroke takes a line along a path. Corners are pointed, and ends are cut off.
func (s *shape) stroke(path []byte, m affine, width float32) {
	s.reset()
	half := width / 2 * float32(math.Sqrt(math.Abs(float64(m.a*m.e-m.b*m.d))))
	var points []vec
	flush := func() {
		if len(points) > 1 {
			s.along(points, half)
		}
		points = points[:0]
	}
	var last uint32
	trace(path, m, func(contour uint32, a, b vec) {
		if contour != last || len(points) == 0 {
			flush()
			points, last = append(points, a), contour
		}
		if b.sub(points[len(points)-1]).length() > 1e-3 {
			points = append(points, b)
		}
	})
	flush()
}

func (s *shape) along(points []vec, half float32) {
	n := len(points)
	closed := points[0].sub(points[n-1]).length() < 1e-3
	if closed {
		n--
	}
	normal := func(i int) vec { // of the line that starts at a point
		d := points[(i+1)%n].sub(points[i%n])
		return vec{d.y, -d.x}.mul(1 / d.length())
	}
	side := func(i int) vec { // from a point to the edge of the stroke
		switch {
		case !closed && i == 0:
			return normal(0).mul(half)
		case !closed && i == n-1:
			return normal(n - 2).mul(half)
		}
		a, b := normal(i+n-1), normal(i)
		sum := a.add(b)
		return sum.mul(2 * half / max(sum.x*sum.x+sum.y*sum.y, 0.5))
	}
	for i := range n {
		if i == n-1 && !closed {
			break
		}
		j := (i + 1) % n
		a, b := side(i), side(j)
		s.line(points[i].add(a), points[j].add(b))
		s.line(points[j].sub(b), points[i].sub(a))
	}
	if !closed {
		a, b := side(0), side(n-1)
		s.line(points[0].sub(a), points[0].add(a))
		s.line(points[n-1].add(b), points[n-1].sub(b))
	}
}

// mask adds up the signed areas beside the lines, as font renderers do.
func (s *shape) mask() *mask {
	m := &mask{rows: []int32{0}}
	if len(s.lines) == 0 {
		return m
	}
	b := box{s.min, s.max}.pixels().Intersect(image.Rect(-far, -far, far, far))
	if b.Empty() {
		return m
	}
	m.bounds = b
	w, h := b.Dx(), b.Dy()
	s.parts, s.heads = s.parts[:0], append(s.heads[:0], make([]int32, h)...)
	for _, l := range s.lines {
		s.split(l[0], l[1], b)
	}
	if len(s.sums) < w+2 {
		s.sums, s.touched = make([]float32, w+2), make([]uint64, w/64+2)
	}
	m.rows = make([]int32, 1, h+1)
	for y := range h {
		for i := s.heads[y]; i != 0; i = s.parts[i-1].next {
			s.area(s.parts[i-1])
		}
		s.sweep(m, w, int32(len(m.spans)))
		m.rows = append(m.rows, int32(len(m.spans)))
	}
	return m
}

// split cuts a line into its rows.
func (s *shape) split(a, b vec, r image.Rectangle) {
	if a.y == b.y {
		return
	}
	left, top := float32(r.Min.X), float32(r.Min.Y)
	a, b = vec{a.x - left, a.y - top}, vec{b.x - left, b.y - top}
	dir := float32(1)
	if a.y > b.y {
		a, b, dir = b, a, -1
	}
	wide, high := float32(r.Dx()), float32(r.Dy())
	slope := (b.x - a.x) / (b.y - a.y)
	for y := max(floor(a.y), 0); y < min(b.y, high); y++ {
		from, to := max(a.y, y), min(b.y, y+1)
		if to <= from {
			continue
		}
		x0, x1 := a.x+(from-a.y)*slope, a.x+(to-a.y)*slope
		s.parts = append(s.parts, part{
			min(max(x0, 0), wide), min(max(x1, 0), wide), (to - from) * dir, s.heads[int(y)],
		})
		s.heads[int(y)] = int32(len(s.parts))
	}
}

func (s *shape) add(x int, v float32) {
	s.sums[x] += v
	s.touched[x>>6] |= 1 << (x & 63)
}

// area adds what a part of a line changes in the pixels of its row: the cover
// to the right of a pixel is the sum of all before it.
func (s *shape) area(p part) {
	x0, x1, d := min(p.from, p.to), max(p.from, p.to), p.height
	i, j := int(x0), int(ceil(x1))
	if j <= i+1 {
		mid := (x0+x1)/2 - float32(i)
		s.add(i, d-d*mid)
		s.add(i+1, d*mid)
		return
	}
	k := 1 / (x1 - x0)
	f, g := 1-(x0-float32(i)), x1-float32(j-1)
	first, last := k*f*f/2, k*g*g/2
	s.add(i, d*first)
	if j == i+2 {
		s.add(i+1, d*(1-first-last))
	} else {
		second := k * (f + 0.5)
		s.add(i+1, d*(second-first))
		for x := i + 2; x < j-1; x++ {
			s.add(x, d*k)
		}
		s.add(j-1, d*(1-second-float32(j-i-3)*k-last))
	}
	s.add(j, d*last)
}

// sweep writes the spans of a row, from the row of spans that starts at first.
func (s *shape) sweep(m *mask, w int, first int32) {
	sum, done := float32(0), 0
	run := func(to int) { // pixels that no line touches are all as covered
		if to = min(to, w); to <= done {
			return
		}
		c := uint8(min(float32(math.Abs(float64(sum))), 1)*255 + 0.5)
		x, n := m.bounds.Min.X, len(m.spans)
		from, end := int32(x+done), int32(x+to)
		same := n > int(first) && m.spans[n-1].to == from
		switch {
		case c == 0:
		case c == 255 && (to-done > 3 || same && m.spans[n-1].at < 0):
			if same && m.spans[n-1].at < 0 {
				m.spans[n-1].to = end
			} else {
				m.spans = append(m.spans, span{from, end, -1})
			}
		default:
			if same && m.spans[n-1].at >= 0 {
				m.spans[n-1].to = end
			} else {
				m.spans = append(m.spans, span{from, end, int32(len(m.cover))})
			}
			for range to - done {
				m.cover = append(m.cover, c)
			}
		}
		done = to
	}
	for i := 0; i <= w>>6; i++ {
		for t := s.touched[i]; t != 0; t &= t - 1 {
			x := i<<6 + bits.TrailingZeros64(t)
			run(x)
			sum += s.sums[x]
			s.sums[x] = 0
			run(x + 1)
		}
		s.touched[i] = 0
	}
	// Rounding leaves a little after the last line, which is not worth a span.
	s.touched[len(s.touched)-1] = 0
}
