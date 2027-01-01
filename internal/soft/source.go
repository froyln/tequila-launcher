//go:build linux || windows

package soft

import (
	"encoding/binary"
	"image"
	"slices"
)

// lightRow is a row of a picture that is already as wide as on screen.
type lightRow struct {
	y      int32 // of the picture
	pixels [][4]uint32
}

// source gives the pixels of an item for the rows of r.
func (b *brush) source(it *item, r image.Rectangle) func(y int) []byte {
	if it.kind == kindGradient {
		return b.gradient(it, r)
	}
	m, img := it.from, it.img
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if it.exact {
		x, y := int(m.c)+img.Rect.Min.X, int(m.f)+img.Rect.Min.Y
		return func(row int) []byte { return img.Pix[img.PixOffset(r.Min.X+x, row+y):] }
	}
	b.out = grow(b.out, r.Dx()*4)
	out := b.out
	if it.nearest || m.b != 0 || m.d != 0 { // nothing in the launcher is turned, so that is not smooth
		return func(row int) []byte {
			for x := range r.Dx() {
				at := m.at(vec{float32(r.Min.X+x) + 0.5, float32(row) + 0.5})
				u, v := min(max(int(at.x), 0), w-1), min(max(int(at.y), 0), h-1)
				copy(out[x*4:x*4+4], img.Pix[img.PixOffset(img.Rect.Min.X+u, img.Rect.Min.Y+v):])
			}
			return out
		}
	}
	if it.stretched() {
		line := r.Dx() * 4
		b.out = grow(b.out, line*r.Dy())
		out := b.out
		b.stretch(it, r, false, out, line)
		return func(y int) []byte { return out[(y-r.Min.Y)*line:] }
	}
	// Each pixel is a mix of those that it covers, or of the closest ones.
	b.rows[0].y, b.rows[1].y = -1, -1
	across := weights(b.across, m.a, m.c, r.Min.X, r.Dx(), w, max(m.a, -m.a, 1))
	down := weights(b.down, m.e, m.f, r.Min.Y, r.Dy(), h, max(m.e, -m.e, 1))
	b.across, b.down = across, down
	b.sum = grow(b.sum, r.Dx())
	sum := b.sum
	return func(row int) []byte {
		d := down[row-r.Min.Y]
		clear(sum)
		for v := d.from; v <= d.to; v++ {
			k := d.weight(v)
			if k == 0 {
				continue
			}
			for x, p := range b.scaled(img, v, across) {
				s := &sum[x]
				s[0] += p[0] * k
				s[1] += p[1] * k
				s[2] += p[2] * k
				s[3] += p[3] * k
			}
		}
		for x, s := range sum {
			p := out[x*4 : x*4+4 : x*4+4]
			p[0], p[1], p[2], p[3] = store[s[0]>>19], store[s[1]>>19], store[s[2]>>19], uint8(s[3]>>24)
		}
		return out
	}
}

// stretched reports if stretch is good enough: for what is much larger on screen,
// and for the little pictures of cards, which are only not exact while they move
// or change size.
func (it *item) stretched() bool {
	m := it.from
	if it.kind != kindImage || it.exact || it.nearest || m.b != 0 || m.d != 0 {
		return false
	}
	most := max(m.a, -m.a, m.e, -m.e)
	return most <= 0.25 || most <= 2 && size(it.bounds) < 1<<17
}

// keep stretches the backdrop only once if it is the same as in the last frame,
// and total pixels are to be drawn.
func (p *Painter) keep(total int) {
	for i := range p.items {
		it := &p.items[i]
		if it.solid && it.stretched() && size(it.bounds) > size(image.Rectangle{Max: p.size})/2 {
			if p.still.id != it.id {
				p.still = still{}
				if total < size(it.bounds)/4 || !slices.ContainsFunc(p.last, func(d drawn) bool { return d.id == it.id }) {
					return
				}
				img := image.NewRGBA(it.bounds)
				b := brushes.Get().(*brush)
				for y := it.bounds.Min.Y; y < it.bounds.Max.Y; y += tileHeight {
					r := it.bounds
					r.Min.Y, r.Max.Y = y, min(y+tileHeight, r.Max.Y)
					b.stretch(it, r, false, img.Pix[img.PixOffset(r.Min.X, y):], img.Stride)
				}
				brushes.Put(b)
				p.still = still{it.id, &picture{RGBA: img, solid: true}}
			}
			it.img, it.exact = p.still.img, true
			it.from = affine{a: 1, e: 1, c: -float32(it.bounds.Min.X), f: -float32(it.bounds.Min.Y)}
			return
		}
	}
	p.still = still{}
}

// stretch is for a picture that is much larger on screen, such as the one behind
// everything. So close to each other, pixels can be mixed as they are stored, and
// only the two closest ones each way.
func (b *brush) stretch(it *item, r image.Rectangle, swap bool, out []byte, stride int) {
	m, img, line := it.from, it.img, r.Dx()*4
	across := weights(b.across, m.a, m.c, r.Min.X, r.Dx(), img.Rect.Dx(), 1)
	down := weights(b.down, m.e, m.f, r.Min.Y, r.Dy(), img.Rect.Dy(), 1)
	b.across, b.down = across, down
	have := [2]int32{-1, -1}
	wide := func(y int32) []byte {
		row := grow(b.wide[y&1], line)
		b.wide[y&1] = row
		if have[y&1] == y {
			return row
		}
		have[y&1] = y
		from := img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+int(y)):]
		widen(row, from, across)
		if swap {
			swapRow(row, row)
		}
		return row
	}
	shares := b.shares[:0]
	for y := 0; y < r.Dy(); y += len(shares) {
		d := down[y]
		shares = shares[:0]
		for _, w := range down[y:] {
			if w.from != d.from || w.to != d.to {
				break
			}
			shares = append(shares, uint16(w.first>>8))
		}
		between(out[y*stride:], stride, wide(d.from), wide(d.to), shares)
	}
	b.shares = shares
}

// scaled is row y of a picture, as wide as on screen. The last two are kept, as
// a picture that grows needs the same ones again.
func (b *brush) scaled(img *picture, y int32, across []weight) [][4]uint32 {
	r := &b.rows[y&1]
	if r.y == y && len(r.pixels) == len(across) {
		return r.pixels
	}
	r.y, r.pixels = y, grow(r.pixels, len(across))
	from := img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+int(y)):]
	for x := range across {
		w := &across[x]
		var s [4]uint32
		for u := w.from; u <= w.to; u++ {
			p, k := from[u*4:u*4+4:u*4+4], w.weight(u)
			s[0] += light[p[0]] * k
			s[1] += light[p[1]] * k
			s[2] += light[p[2]] * k
			s[3] += uint32(p[3]) * 257 * k
		}
		r.pixels[x] = [4]uint32{s[0] >> 16, s[1] >> 16, s[2] >> 16, s[3] >> 16}
	}
	return r.pixels
}

// weight is how much of each pixel from from to to goes into one on screen, of
// 65536 in all.
type weight struct {
	from, to         int32
	first, mid, last uint32
}

func (w *weight) weight(i int32) uint32 {
	switch i {
	case w.from:
		return w.first
	case w.to:
		return w.last
	}
	return w.mid
}

// weights is for n pixels from start on, at scale*x+offset in a picture that has
// size pixels. Each takes wide of those. They are written over all.
func weights(all []weight, scale, offset float32, start, n, size int, wide float32) []weight {
	all = grow(all, n)
	for i := range all {
		mid := scale*(float32(start+i)+0.5) + offset
		lo, hi := min(max(mid-wide/2, 0), float32(size)), min(max(mid+wide/2, 0), float32(size))
		w := &all[i]
		*w = weight{}
		w.from = int32(min(int(lo), size-1))
		w.to = max(int32(min(int(ceil(hi))-1, size-1)), w.from)
		if w.from == w.to {
			w.first = 65536
			continue
		}
		k := 65536 / (hi - lo)
		w.first, w.mid = uint32((float32(w.from+1)-lo)*k), uint32(k)
		w.last = 65536 - w.first - w.mid*uint32(w.to-w.from-1)
	}
	return all
}

// inkAt is the colour of a gradient at a pixel.
func (it *item) inkAt(x, y int) ink {
	t := it.from.at(vec{float32(x) + 0.5, float32(y) + 0.5}).x
	k := uint64(min(max(t, 0), 1)*65536 + 0.5)
	part := func(a, b uint32) uint32 { return uint32((uint64(a)*(65536-k) + uint64(b)*k) >> 16) }
	a, b := it.color, it.to
	return ink{part(a.r, b.r), part(a.g, b.g), part(a.b, b.b), part(a.a, b.a)}
}

func (b *brush) gradient(it *item, r image.Rectangle) func(y int) []byte {
	b.out = grow(b.out, r.Dx()*4)
	out, drawn := b.out, false
	return func(y int) []byte {
		if it.from.b == 0 && drawn { // all rows are the same
			return out
		}
		drawn = true
		for x := range r.Dx() {
			c := it.inkAt(r.Min.X+x, y)
			binary.LittleEndian.PutUint32(out[x*4:], c.word()&0xffffff|c.a>>8<<24)
		}
		return out
	}
}
