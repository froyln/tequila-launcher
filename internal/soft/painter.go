//go:build linux || windows

package soft

import (
	"encoding/binary"
	"image"
	"math"
	"math/bits"

	"gioui.org/op"
)

// Painter remembers what it drew last, to find out what changed.
type Painter struct {
	size   image.Point
	items  []item
	clips  []region
	last   []drawn // of the frame before
	later  []call
	states []affine
	stack  []affine
	layers []int32
	masks  map[maskKey]*mask
	images map[any]*picture
	frame  int
	serial uint64 // of pictures, as an address can be used again
	shape  shape
	still  still
}

// still is the backdrop as large as on screen, while a lot moves in front of it.
type still struct {
	id  uint64
	img *picture
}

// drawn is what is left of an item once it is drawn.
type drawn struct {
	id     uint64
	bounds image.Rectangle
}

const (
	kindColor = iota
	kindGradient
	kindImage
	kindLayer // the items up to end are drawn apart and then added as one
)

// item is one thing to draw.
type item struct {
	drawn
	kind    uint8
	nearest bool
	solid   bool // nothing shows through, other than by the clip
	clip    int32
	end     int32
	opacity float32
	color   ink
	to      ink    // the second colour of a gradient
	fading  bool   // a solid picture that lets others through for a moment
	exact   bool   // a picture as large as on screen
	from    affine // from pixels to the gradient or to the picture
	img     *picture
}

// region is a shape inside of another.
type region struct {
	parent int32
	area   box
	id     uint64 // of this shape and all around it
	path   []byte // nil for a rectangle on whole pixels
	key    maskKey
	at     image.Point
	mask   *mask
}

type maskKey struct {
	hash  uint64 // of the path, by Gio
	m     affine
	width float32 // of a stroke, or 0
}

// picture is an image that was drawn in the last frame.
type picture struct {
	*image.RGBA
	id    uint64
	solid bool
	full  [][2]int32 // the part of each row that nothing shows through
	used  int
}

// fullRows finds the longest such part, or close to it, as pictures with round
// corners have one and the others have none that is worth it.
func fullRows(img *image.RGBA) [][2]int32 {
	rows := make([][2]int32, img.Rect.Dy())
	for y := range rows {
		pix := img.Pix[y*img.Stride:][:img.Rect.Dx()*4]
		from := 0
		for x := 0; x <= len(pix); x += 4 {
			if x < len(pix) && pix[x+3] == 255 {
				continue
			}
			if n := int32((x - from) / 4); n > rows[y][1]-rows[y][0] {
				rows[y] = [2]int32{int32(from / 4), int32(x / 4)}
			}
			from = x + 4
		}
	}
	return rows
}

// mix adds v to an identity.
func mix(id, v uint64) uint64 {
	hi, lo := bits.Mul64(id^0x9e3779b97f4a7c15, v^0xa0761d6478bd642f)
	return hi ^ lo ^ v
}

func mixFloats(id uint64, v ...float32) uint64 {
	for _, f := range v {
		id = mix(id, uint64(math.Float32bits(f)))
	}
	return id
}

func mixArea(id uint64, r image.Rectangle) uint64 {
	id = mix(id, uint64(uint32(r.Min.X))<<32|uint64(uint32(r.Min.Y)))
	return mix(id, uint64(uint32(r.Max.X))<<32|uint64(uint32(r.Max.Y)))
}

// Frame reads the operations for a window of the given size and returns the
// areas that differ from the frame before. All is different the first time.
func (p *Painter) Frame(o *op.Ops, size image.Point) []image.Rectangle {
	p.last = p.last[:0]
	for i := range p.items {
		if p.items[i].kind != kindLayer {
			p.last = append(p.last, p.items[i].drawn)
		}
	}
	p.frame++
	p.read(whole(listOf(o)), size)
	for k, v := range p.images {
		if v.used != p.frame {
			delete(p.images, k)
		}
	}
	if size != p.size {
		p.size = size
		return []image.Rectangle{{Max: size}}
	}
	return p.changes()
}

// Forget frees what can be made again. The next frame is drawn in full.
func (p *Painter) Forget() { *p = Painter{frame: p.frame, serial: p.serial} }

// read turns operations into items, as the collect functions of gioui.org/gpu do.
func (p *Painter) read(c call, size image.Point) {
	clear(p.items)
	clear(p.clips)
	p.items, p.clips, p.later = p.items[:0], p.clips[:0], p.later[:0]
	p.stack, p.layers = p.stack[:0], p.layers[:0]
	if p.images == nil {
		p.images, p.masks = map[any]*picture{}, map[maskKey]*mask{}
	}
	window := boxOf(image.Rectangle{Max: size})
	type state struct {
		m        affine
		clip     int32
		kind     uint8
		nearest  bool
		img      *picture
		color    [2][4]byte
		from, to vec
	}
	start := state{m: identity, clip: -1, color: [2][4]byte{{3: 255}}}
	s := start
	var path []byte
	var hash uint64
	var width float32
	push := func(c region) {
		c.parent = s.clip
		if s.clip >= 0 {
			outer := &p.clips[s.clip]
			c.area = c.area.and(outer.area)
			c.id = outer.id
		}
		if c.path != nil {
			c.id = mixFloats(mix(c.id, c.key.hash), c.key.m.a, c.key.m.b, c.key.m.c, c.key.m.d, c.key.m.e, c.key.m.f, c.key.width)
			c.id = mix(c.id, uint64(uint32(c.at.X))<<32|uint64(uint32(c.at.Y)))
		}
		p.clips = append(p.clips, c)
		s.clip = int32(len(p.clips) - 1)
	}
	// rect is a rectangle that may be turned or between pixels.
	rect := func(b box) {
		area := s.m.box(b)
		if s.m.b != 0 || s.m.d != 0 {
			m, at := s.m.split()
			push(region{area: area, path: rectPath(b), at: at, key: maskKey{hash: mixFloats(1, b.min.x, b.min.y, b.max.x, b.max.y), m: m}})
			return
		}
		area = area.and(window) // some are a million pixels wide
		if area.whole() || area.empty() {
			push(region{area: area})
			return
		}
		x, y := floor(area.min.x), floor(area.min.y)
		b = box{area.min.sub(vec{x, y}), area.max.sub(vec{x, y})}
		push(region{area: area, path: rectPath(b), at: image.Pt(int(x), int(y)), key: maskKey{hash: mixFloats(2, b.min.x, b.min.y, b.max.x, b.max.y), m: identity}})
	}
	visit := func(data []byte, refs []any) {
		switch data[0] {
		case opTransform:
			if data[1] != 0 {
				p.stack = append(p.stack, s.m)
			}
			a, c, e := point(data[2:]), point(data[10:]), point(data[18:])
			s.m = s.m.mul(affine{a.x, a.y, c.x, c.y, e.x, e.y})
		case opPopTransform:
			s.m = p.stack[len(p.stack)-1]
			p.stack = p.stack[:len(p.stack)-1]
		case opSave:
			id := number(data[1:])
			for len(p.states) <= id {
				p.states = append(p.states, identity)
			}
			p.states[id] = s.m
		case opLoad:
			s = start
			s.m = p.states[number(data[1:])]

		case opPushOpacity:
			p.layers = append(p.layers, int32(len(p.items)))
			p.items = append(p.items, item{kind: kindLayer, opacity: float(data[1:]), clip: -1})
		case opPopOpacity:
			p.endLayer()

		case opPath:
			hash = binary.LittleEndian.Uint64(data[1:])
		case opAux:
			path = data[1:]
		case opStroke:
			width = float(data[1:])
		case opClip:
			b := box{vec{float32(number(data[1:])), float32(number(data[5:]))}, vec{float32(number(data[9:])), float32(number(data[13:]))}}
			if len(path) == 0 {
				rect(b)
			} else {
				m, at := s.m.split()
				if data[17] == 1 {
					width = 0
				}
				push(region{area: s.m.box(b), path: path, at: at, key: maskKey{hash, m, width}})
			}
			path, width = nil, 0
		case opPopClip:
			s.clip = p.clips[s.clip].parent

		case opColor:
			s.kind = kindColor
			s.color[0] = [4]byte(data[1:5])
		case opGradient:
			s.kind = kindGradient
			s.from, s.to = point(data[1:]), point(data[9:])
			s.color = [2][4]byte{[4]byte(data[17:21]), [4]byte(data[21:25])}
		case opImage:
			s.kind, s.nearest = kindImage, data[1] == 1
			s.img = p.picture(refs[1], refs[0].(*image.RGBA))

		case opPaint:
			outer := s.clip
			it := item{kind: s.kind, opacity: 1}
			if s.kind == kindImage {
				size := s.img.Rect.Size()
				rect(box{max: vec{float32(size.X), float32(size.Y)}})
			}
			area := window
			if s.clip >= 0 {
				area = area.and(p.clips[s.clip].area)
			}
			if area.empty() {
				s.clip = outer
				return
			}
			it.bounds, it.clip = area.pixels(), s.clip
			it.id = mixArea(uint64(s.kind), it.bounds)
			if s.clip >= 0 {
				it.id = mix(it.id, p.clips[s.clip].id)
				for it.clip >= 0 && p.clips[it.clip].path == nil {
					it.clip = p.clips[it.clip].parent
				}
			}
			switch s.kind {
			case kindColor:
				it.color = inkOf(s.color[0])
				it.solid = s.color[0][3] == 255
				it.id = mix(it.id, uint64(u32(s.color[0][:])))
			case kindGradient:
				it.color, it.to = inkOf(s.color[0]), inkOf(s.color[1])
				it.solid = s.color[0][3] == 255 && s.color[1][3] == 255
				it.from = gradientMap(s.from, s.to).mul(s.m.inverse())
				it.id = mix(it.id, uint64(u32(s.color[0][:]))<<32|uint64(u32(s.color[1][:])))
			case kindImage:
				it.img, it.nearest, it.solid = s.img, s.nearest, s.img.solid
				it.from = imageMap(s.m, s.img.Rect.Size())
				it.exact = it.from.a == 1 && it.from.e == 1 && it.from.b == 0 && it.from.d == 0
				it.id = mix(it.id, s.img.id)
			}
			if s.kind != kindColor {
				it.id = mixFloats(it.id, it.from.a, it.from.b, it.from.c, it.from.d, it.from.e, it.from.f)
			}
			s.clip = outer
			p.items = append(p.items, it)
		}
	}
	c.walk(&p.later, visit)
	for i := 0; i < len(p.later); i++ {
		p.later[i].walk(&p.later, visit)
	}
}

// imageMap finds the place in a picture for each place in the window.
func imageMap(m affine, size image.Point) affine {
	w, h := float32(size.X), float32(size.Y)
	if m.b != 0 || m.d != 0 {
		return m.inverse()
	}
	// The picture takes whole pixels, as in Gio, which also keeps it sharp.
	r := boxOf(m.box(box{max: vec{w, h}}).pixels())
	a, e := w/(r.max.x-r.min.x), h/(r.max.y-r.min.y)
	to := affine{a: a, c: -r.min.x * a, e: e, f: -r.min.y * e}
	if m.a < 0 {
		to.a, to.c = -a, r.max.x*a
	}
	if m.e < 0 {
		to.e, to.f = -e, r.max.y*e
	}
	return to
}

// gradientMap finds how far a place is between two points.
func gradientMap(from, to vec) affine {
	d := to.sub(from)
	d = d.mul(1 / max(d.x*d.x+d.y*d.y, 1e-9))
	return affine{a: d.x, b: d.y, c: -from.x*d.x - from.y*d.y, e: 1}
}

// rectPath is the outline of a rectangle as Gio writes paths.
func rectPath(b box) []byte {
	var path []byte
	corners := [4]vec{b.min, {b.max.x, b.min.y}, b.max, {b.min.x, b.max.y}}
	for i, from := range corners {
		to := corners[(i+1)%4]
		for _, v := range []uint32{1, pathLine, math.Float32bits(from.x), math.Float32bits(from.y), math.Float32bits(to.x), math.Float32bits(to.y), 0, 0, 0, 0} {
			path = binary.LittleEndian.AppendUint32(path, v)
		}
	}
	return path
}

func (p *Painter) picture(handle any, img *image.RGBA) *picture {
	v := p.images[handle]
	if v == nil {
		p.serial++
		v = &picture{RGBA: img, id: p.serial, solid: img.Opaque()}
		if !v.solid {
			v.full = fullRows(img)
		}
		p.images[handle] = v
	}
	v.used = p.frame
	return v
}

// endLayer closes the innermost group of items that are see-through together.
func (p *Painter) endLayer() {
	start := p.layers[len(p.layers)-1]
	p.layers = p.layers[:len(p.layers)-1]
	layer, inside := p.items[start], p.items[start+1:]
	for i := range inside {
		inside[i].id = mixFloats(inside[i].id, layer.opacity)
		layer.bounds = layer.bounds.Union(inside[i].bounds)
	}
	switch {
	case len(inside) == 0 || layer.opacity == 0:
		p.items = p.items[:start]
	case layer.opacity == 1:
		copy(p.items[start:], inside)
		for i := range inside {
			if p.items[int(start)+i].kind == kindLayer {
				p.items[int(start)+i].end--
			}
		}
		p.items = p.items[:len(p.items)-1]
	case len(inside) == 1: // the same without a layer
		one := inside[0]
		one.opacity *= layer.opacity
		one.solid = false
		p.items = append(p.items[:start], one)
	default:
		layer.end = int32(len(p.items))
		p.items[start] = layer
	}
}

// changes compares this frame with the last. What both have in the same order
// looks the same, other than where something that only one of them has was drawn.
func (p *Painter) changes() []image.Rectangle {
	var areas []image.Rectangle
	places := make(map[uint64][]int32, len(p.last)) // every item, by what it is
	first := 0                                      // most frames begin and end like the last
	now := make([]drawn, 0, len(p.items))
	for i := range p.items {
		if p.items[i].kind != kindLayer {
			now = append(now, p.items[i].drawn)
		}
	}
	old := p.last
	for first < len(now) && first < len(old) && now[first] == old[first] {
		first++
	}
	now, old = now[first:], old[first:]
	for len(now) > 0 && len(old) > 0 && now[len(now)-1] == old[len(old)-1] {
		now, old = now[:len(now)-1], old[:len(old)-1]
	}
	for i, d := range old {
		places[d.id] = append(places[d.id], int32(i))
	}
	next := 0 // of old, as the order has to be the same
	for _, d := range now {
		at := -1
		list := places[d.id]
		for len(list) > 0 && at < 0 {
			if int(list[0]) >= next {
				at = int(list[0])
			}
			list = list[1:]
		}
		places[d.id] = list
		if at < 0 {
			areas = join(areas, d.bounds)
			continue
		}
		for ; next < at; next++ {
			areas = join(areas, old[next].bounds)
		}
		next++
	}
	for ; next < len(old); next++ {
		areas = join(areas, old[next].bounds)
	}
	return areas
}

// join adds r to areas that do not overlap much.
func join(areas []image.Rectangle, r image.Rectangle) []image.Rectangle {
	for i := 0; i < len(areas); i++ {
		both := areas[i].Union(r)
		if r.In(areas[i]) {
			return areas
		}
		// A few rectangles are quicker than many, even if some of it is the same.
		if size(both) <= (size(areas[i])+size(r))*5/4 || len(areas) >= 24 {
			r = both
			areas[i] = areas[len(areas)-1]
			areas = areas[:len(areas)-1]
			i = -1
		}
	}
	return append(areas, r)
}

func size(r image.Rectangle) int { return r.Dx() * r.Dy() }
