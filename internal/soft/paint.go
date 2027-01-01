//go:build linux || windows

package soft

import (
	"encoding/binary"
	"image"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// Canvas is what the window shows, four bytes for each pixel.
type Canvas struct {
	Pix    []byte
	Stride int
	Rect   image.Rectangle
	Swap   bool // blue comes first and not red
}

func (c *Canvas) row(y, from, to int) []byte {
	at := (y - c.Rect.Min.Y) * c.Stride
	return c.Pix[at+(from-c.Rect.Min.X)*4 : at+(to-c.Rect.Min.X)*4 : at+(to-c.Rect.Min.X)*4]
}

// Colours are mixed as amounts of light, like on a graphics card.
var (
	light [256]uint32 // of a stored value, up to 65535
	store [8192]uint8 // the value for an amount of light, without its last 3 bits
)

func init() {
	for i := range light {
		v := float64(i) / 255
		if v <= 0.04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		light[i] = uint32(v*65535 + 0.5)
	}
	for i := range store {
		v := (float64(i)*8 + 3.5) / 65535
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		store[i] = uint8(min(v*255+0.5, 255))
	}
}

// ink is a colour as amounts of light, less the more it lets through.
type ink struct{ r, g, b, a uint32 }

func inkOf(c [4]byte) ink {
	a := uint32(c[3]) * 257
	return ink{
		(light[c[0]]*a + 32767) / 65535,
		(light[c[1]]*a + 32767) / 65535,
		(light[c[2]]*a + 32767) / 65535, a,
	}
}

func (c ink) fade(v float32) ink {
	k := uint32(v*65536 + 0.5)
	return ink{scale(c.r, k), scale(c.g, k), scale(c.b, k), scale(c.a, k)}
}

func scale(v, k uint32) uint32 { return uint32(uint64(v) * uint64(k) >> 16) }

// word is a colour that hides all, as it is stored.
func (c ink) word() uint32 {
	return uint32(store[c.r>>3]) | uint32(store[c.g>>3])<<8 | uint32(store[c.b>>3])<<16 | 0xff000000
}

// The window is drawn in tiles, as what hides the rest differs between them.
const (
	tileWidth  = 1024
	tileHeight = 64
)

// Paint draws the areas of the last frame onto c.
func (p *Painter) Paint(c *Canvas, areas []image.Rectangle) {
	var tiles []image.Rectangle
	total := 0
	for _, r := range areas {
		r = r.Intersect(c.Rect)
		total += size(r)
		for y := r.Min.Y; y < r.Max.Y; y += tileHeight {
			for x := r.Min.X; x < r.Max.X; x += tileWidth {
				tiles = append(tiles, image.Rect(x, y, x+tileWidth, y+tileHeight).Intersect(r))
			}
		}
	}
	p.shapes(areas)
	p.keep(total)
	// Waking others costs more than it saves, unless the window is a large one.
	workers := min(1+total/(5<<19), 4, runtime.GOMAXPROCS(0), len(tiles))
	var next atomic.Int32
	work := func() {
		b := brushes.Get().(*brush)
		defer brushes.Put(b)
		b.p = p
		for i := int(next.Add(1)); i <= len(tiles); i = int(next.Add(1)) {
			b.tile(c, tiles[i-1])
		}
		b.p = nil
	}
	var done sync.WaitGroup
	for i := 1; i < workers; i++ {
		done.Go(work)
	}
	work()
	done.Wait()
}

// maskBytes is how much is kept of shapes that are not in the last frame.
const maskBytes = 2 << 20

// shapes makes the masks for what is in the areas.
func (p *Painter) shapes(areas []image.Rectangle) {
	for i := range p.items {
		it := &p.items[i]
		for at := it.clip; at >= 0; at = p.clips[at].parent {
			c := &p.clips[at]
			if c.path == nil || c.mask != nil || !overlaps(areas, it.bounds) {
				continue
			}
			m := p.masks[c.key]
			if m == nil {
				if c.key.width > 0 {
					p.shape.stroke(c.path, c.key.m, c.key.width)
				} else {
					p.shape.outline(c.path, c.key.m)
				}
				m = p.shape.mask()
				p.masks[c.key] = m
			}
			m.used, c.mask = p.frame, m
		}
	}
	total := 0
	for _, m := range p.masks {
		total += m.bytes()
	}
	if total > maskBytes {
		for i := range p.clips {
			if m := p.masks[p.clips[i].key]; m != nil {
				m.used = p.frame
			}
		}
		for k, m := range p.masks {
			if m.used < p.frame {
				delete(p.masks, k)
			}
		}
	}
}

func overlaps(areas []image.Rectangle, r image.Rectangle) bool {
	for _, a := range areas {
		if a.Overlaps(r) {
			return true
		}
	}
	return false
}

// brush has what is needed to draw one tile after the other.
type brush struct {
	p      *Painter
	runs   []run
	spare  []run
	cover  []uint8
	pixels []byte
	out    []byte
	sum    [][4]uint32
	rows   [2]lightRow
	wide   [2][]byte
	shares []uint16
	across []weight
	down   []weight
	layers []*Canvas
	depth  int
	table  [4][256]uint8
	covers []cover
	top    int // of the tile
	masks  []*region
	over   []*cover
}

// cover is a later item that hides part of each row of a tile.
type cover struct {
	item   int32
	bounds image.Rectangle
	rows   [tileHeight][2]int32
}

var brushes = sync.Pool{New: func() any { return new(brush) }}

// run is a part of a row, with the cover of its pixels or nil if that is full.
type run struct {
	from, to int
	cover    []uint8
}

func (b *brush) tile(c *Canvas, r image.Rectangle) {
	items := b.p.items
	first := 0
	for i := len(items) - 1; i > 0; i-- { // what is under this cannot be seen
		if items[i].solid && b.hides(&items[i], r) {
			first = i
			break
		}
	}
	if first == 0 && (len(items) == 0 || !items[0].solid || !b.hides(&items[0], r)) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			fillWord(c.row(y, r.Min.X, r.Max.X), 0xffffffff)
		}
	}
	b.top = r.Min.Y
	b.hidden(r, int32(first))
	// An item in a layer is never solid on its own, so first is not in one.
	b.draw(c, r, int32(first), int32(len(items)))
}

// hidden finds what need not be drawn as something else comes over it, such as
// the backdrop behind the pictures of a list.
func (b *brush) hidden(r image.Rectangle, first int32) {
	b.covers = b.covers[:0]
	items := b.p.items
	for i := first + 1; i < int32(len(items)) && len(b.covers) < 32; i++ {
		it := &items[i]
		if it.kind == kindLayer {
			i = it.end - 1
			continue
		}
		area := it.bounds.Intersect(r)
		if size(area) < 2048 || it.opacity < 1 || !it.solid && !(it.kind == kindImage && it.exact) {
			continue
		}
		b.covers = append(b.covers, cover{item: i, bounds: area})
		rows := &b.covers[len(b.covers)-1].rows
		for y := area.Min.Y; y < area.Max.Y; y++ {
			from, to := int32(area.Min.X), int32(area.Max.X)
			if !it.solid {
				full, at := it.img.full[y+int(it.from.f)], int32(it.from.c)
				from, to = max(from, full[0]-at), min(to, full[1]-at)
			}
			for at := it.clip; at >= 0; at = b.p.clips[at].parent {
				c := &b.p.clips[at]
				if c.path == nil {
					continue
				}
				var long span
				for _, s := range c.mask.row(y - c.at.Y) {
					if s.at < 0 && s.to-s.from > long.to-long.from {
						long = s
					}
				}
				from, to = max(from, long.from+int32(c.at.X)), min(to, long.to+int32(c.at.X))
			}
			rows[y-r.Min.Y] = [2]int32{from, max(from, to)}
		}
	}
}

func (b *brush) hides(it *item, r image.Rectangle) bool {
	if !r.In(it.bounds) {
		return false
	}
	for at := it.clip; at >= 0; at = b.p.clips[at].parent {
		c := &b.p.clips[at]
		if c.path != nil && !c.mask.fills(r.Sub(c.at)) {
			return false
		}
	}
	return true
}

func (b *brush) draw(c *Canvas, r image.Rectangle, from, to int32) {
	for i := from; i < to; i++ {
		it := &b.p.items[i]
		area := it.bounds.Intersect(r)
		if it.kind != kindLayer {
			if !area.Empty() {
				b.item(c, i, area)
			}
			continue
		}
		if !area.Empty() {
			b.layer(c, it, area, i+1)
		}
		i = it.end - 1
	}
}

// layer draws items apart from the rest, and adds them as one picture.
func (b *brush) layer(c *Canvas, it *item, r image.Rectangle, from int32) {
	if b.depth == len(b.layers) {
		b.layers = append(b.layers, &Canvas{Pix: make([]byte, tileWidth*tileHeight*4)})
	}
	l := b.layers[b.depth]
	l.Rect, l.Stride, l.Swap = r, r.Dx()*4, c.Swap
	clear(l.Pix[:l.Stride*r.Dy()])
	b.depth++
	b.draw(l, r, from, it.end)
	b.depth--
	opacity := uint32(it.opacity*65536 + 0.5)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		blendRow(c.row(y, r.Min.X, r.Max.X), l.row(y, r.Min.X, r.Max.X), nil, opacity)
	}
}

// clip finds the shapes that matter for an item in an area of a tile, and what
// will come over it.
func (b *brush) clip(index int32, area image.Rectangle) {
	b.masks, b.over = b.masks[:0], b.over[:0]
	for at := b.p.items[index].clip; at >= 0; at = b.p.clips[at].parent {
		if c := &b.p.clips[at]; c.path != nil && !c.mask.fills(area.Sub(c.at)) {
			b.masks = append(b.masks, c)
		}
	}
	for i := range b.covers {
		if c := &b.covers[i]; c.item > index && c.bounds.Overlaps(area) {
			b.over = append(b.over, c)
		}
	}
}

// clipped has the parts of a row that are inside of all clips.
func (b *brush) clipped(y, from, to int) []run {
	b.runs = append(b.runs[:0], run{from: from, to: to})
	for _, c := range b.over {
		row := c.rows[y-b.top]
		b.cut(int(row[0]), int(row[1]))
	}
	b.cover = b.cover[:0]
	for _, c := range b.masks {
		spans := c.mask.row(y - c.at.Y)
		b.spare = b.spare[:0]
		for _, r := range b.runs {
			for len(spans) > 0 && int(spans[0].to)+c.at.X <= r.from {
				spans = spans[1:]
			}
			for _, s := range spans {
				from, to := max(int(s.from)+c.at.X, r.from), min(int(s.to)+c.at.X, r.to)
				if from >= to {
					break
				}
				both := run{from: from, to: to}
				if s.at >= 0 {
					at := int(s.at) + from - c.at.X - int(s.from)
					both.cover = c.mask.cover[at : at+to-from]
				}
				if r.cover != nil {
					outer := r.cover[from-r.from : to-r.from]
					if both.cover == nil {
						both.cover = outer
					} else {
						n := len(b.cover)
						for i, v := range both.cover {
							b.cover = append(b.cover, uint8((uint32(v)*uint32(outer[i])+127)/255))
						}
						both.cover = b.cover[n:]
					}
				}
				b.spare = append(b.spare, both)
			}
		}
		b.runs, b.spare = b.spare, b.runs
	}
	return b.runs
}

// cut takes away what is between two places.
func (b *brush) cut(from, to int) {
	if from >= to {
		return
	}
	b.spare = b.spare[:0]
	for _, r := range b.runs {
		if r.to <= from || r.from >= to {
			b.spare = append(b.spare, r)
			continue
		}
		if r.from < from {
			b.spare = append(b.spare, run{from: r.from, to: from})
		}
		if r.to > to {
			b.spare = append(b.spare, run{from: to, to: r.to})
		}
	}
	b.runs, b.spare = b.spare, b.runs
}

func (b *brush) item(c *Canvas, index int32, r image.Rectangle) {
	it := &b.p.items[index]
	if it.kind == kindColor {
		b.fill(c, index, r)
		return
	}
	if it.kind == kindGradient && it.from.a == 0 {
		b.shade(c, index, r)
		return
	}
	b.clip(index, r)
	opacity := uint32(it.opacity*65536 + 0.5)
	if it.solid && it.stretched() && len(b.masks)+len(b.over) == 0 {
		b.stretch(it, r, c.Swap, c.Pix[(r.Min.Y-c.Rect.Min.Y)*c.Stride+(r.Min.X-c.Rect.Min.X)*4:], c.Stride)
		return
	}
	source := b.source(it, r)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		runs := b.clipped(y, r.Min.X, r.Max.X)
		if len(runs) == 0 {
			continue
		}
		pixels := source(y)
		for _, s := range runs {
			to, from := c.row(y, s.from, s.to), pixels[(s.from-r.Min.X)*4:(s.to-r.Min.X)*4]
			i, j := it.full(y, s)
			if opacity == 65536 && i < j {
				if c.Swap {
					swapRow(to[i:j], from[i:j])
				} else {
					copy(to[i:j], from[i:j])
				}
				b.blendRow(c, to[:i], from, nil, opacity)
				b.blendRow(c, to[j:], from[j:], nil, opacity)
				continue
			}
			if i >= j {
				b.blendRow(c, to, from, s.cover, opacity)
				continue
			}
			if c.Swap {
				b.pixels = grow(b.pixels, len(from))
				swapRow(b.pixels, from)
				from = b.pixels
			}
			blendRow(to[:i], from, nil, opacity)
			over(to[i:j], from[i:j], opacity>>8)
			blendRow(to[j:], from[j:], nil, opacity)
		}
	}
}

// blendRow is for pixels that still have red first.
func (b *brush) blendRow(c *Canvas, to, from []byte, cover []uint8, opacity uint32) {
	if c.Swap {
		b.pixels = grow(b.pixels, len(to))
		swapRow(b.pixels, from[:len(to)])
		from = b.pixels
	}
	blendRow(to, from, cover, opacity)
}

// full is the part of a run, in bytes, where a picture hides what is behind it,
// other than for the opacity of all of it.
func (it *item) full(y int, s run) (from, to int) {
	switch {
	case s.cover != nil:
		return 0, 0
	case it.solid || it.kind == kindImage && it.img.solid:
		return 0, (s.to - s.from) * 4
	case !it.exact:
		return 0, 0
	}
	row, at := it.img.full[y+int(it.from.f)], int(it.from.c)+s.from
	n := s.to - s.from
	return min(max(int(row[0])-at, 0), n) * 4, min(max(int(row[1])-at, 0), n) * 4
}

func (b *brush) fill(c *Canvas, index int32, r image.Rectangle) {
	it := &b.p.items[index]
	k := it.color.fade(it.opacity)
	if c.Swap {
		k.r, k.b = k.b, k.r
	}
	if k.a == 0 {
		return
	}
	b.clip(index, r)
	fast := b.prepare(k, size(r))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for _, s := range b.clipped(y, r.Min.X, r.Max.X) {
			b.plain(c.row(y, s.from, s.to), k, s.cover, fast)
		}
	}
}

// shade draws a gradient that goes down, whose rows are each of one colour.
func (b *brush) shade(c *Canvas, index int32, r image.Rectangle) {
	it := &b.p.items[index]
	b.clip(index, r)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		k := it.inkAt(r.Min.X, y).fade(it.opacity)
		if c.Swap {
			k.r, k.b = k.b, k.r
		}
		fast := b.prepare(k, r.Dx())
		for _, s := range b.clipped(y, r.Min.X, r.Max.X) {
			b.plain(c.row(y, s.from, s.to), k, s.cover, fast)
		}
	}
}

// prepare works out what a colour makes of everything that could be behind it,
// if that is less work than doing so for n pixels.
func (b *brush) prepare(k ink, n int) bool {
	if k.a == 65535 || n < 600 {
		return false
	}
	for i, v := range [3]uint32{k.r, k.g, k.b} {
		for d := range 256 {
			b.table[i][d] = store[(v+light[d]*(65536-k.a)>>16)>>3]
		}
	}
	for d := range 256 {
		b.table[3][d] = uint8((k.a + uint32(d)*257*(65536-k.a)>>16) >> 8)
	}
	return true
}

func (b *brush) plain(to []byte, k ink, cover []uint8, fast bool) {
	switch {
	case cover != nil:
		coverRow(to, k, k.word(), cover)
	case k.a == 65535:
		fillWord(to, k.word())
	case fast:
		t := &b.table
		for i := 0; i+3 < len(to); i += 4 {
			p := to[i : i+4 : i+4]
			p[0], p[1], p[2], p[3] = t[0][p[0]], t[1][p[1]], t[2][p[2]], t[3][p[3]]
		}
	default:
		for i := 0; i+3 < len(to); i += 4 {
			blend(to[i:i+4:i+4], k.r, k.g, k.b, k.a)
		}
	}
}

func fillWord(to []byte, word uint32) {
	if len(to) < 4 {
		return
	}
	binary.LittleEndian.PutUint32(to, word)
	for n := 4; n < len(to); n *= 2 {
		copy(to[n:], to[:n])
	}
}

// blend puts an amount of light over what is there.
func blend(to []byte, r, g, b, a uint32) {
	rest := 65536 - a
	to[0] = store[min(r+light[to[0]]*rest>>16, 65535)>>3]
	to[1] = store[min(g+light[to[1]]*rest>>16, 65535)>>3]
	to[2] = store[min(b+light[to[2]]*rest>>16, 65535)>>3]
	to[3] = uint8(min(a+uint32(to[3])*257*rest>>16, 65535) >> 8)
}

func coverRow(to []byte, k ink, word uint32, cover []uint8) {
	for i, v := range cover {
		p := to[i*4 : i*4+4 : i*4+4]
		if v == 255 && k.a == 65535 {
			binary.LittleEndian.PutUint32(p, word)
			continue
		}
		c := uint32(v) * 257
		blend(p, k.r*c>>16, k.g*c>>16, k.b*c>>16, k.a*c>>16)
	}
}

func blendRow(to, from []byte, cover []uint8, opacity uint32) {
	for i := 0; i+3 < len(to) && i+3 < len(from); i += 4 {
		s, d := from[i:i+4:i+4], to[i:i+4:i+4]
		k := opacity
		if cover != nil {
			k = scale(k, uint32(cover[i/4])*65536/255)
		}
		if s[3] == 0 && s[0]|s[1]|s[2] == 0 || k == 0 {
			continue
		}
		if s[3] == 255 && k >= 65535 {
			end := i + 4 // most of a picture is like that
			for end+3 < len(to) && end+3 < len(from) && from[end+3] == 255 && (cover == nil || cover[end/4] == 255) {
				end += 4
			}
			copy(to[i:end], from[i:end])
			i = end - 4
			continue
		}
		blend(d, scale(light[s[0]], k), scale(light[s[1]], k), scale(light[s[2]], k), scale(uint32(s[3])*257, k))
	}
}

func grow[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}
