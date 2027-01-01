//go:build linux || windows

// Package soft draws Gio's operations with the processor, and only the parts of
// the window that changed. A graphics driver costs more memory than all the rest
// of the launcher, which shows a still picture nearly all the time.
package soft

import (
	"encoding/binary"
	"image"
	"math"
	"unsafe"

	"gioui.org/op"
)

// The operations as Gio v0.10 writes them, see gioui.org/internal/ops. Gio has no
// public way to read them. TestLayout fails if a new version differs.
const (
	opMacro = iota + 200
	opCall
	opDefer
	opTransform
	opPopTransform
	opPushOpacity
	opPopOpacity
	opImage
	opPaint
	opColor
	opGradient
	opPass
	opPopPass
	opInput
	opKeyHint
	opSave
	opLoad
	opAux
	opClip
	opPopClip
	opCursor
	opPath
	opStroke
	opLabel
	opDesc
	opClass
	opSelected
	opEnabled
	opAction
	opEnd
)

// sizes has the bytes and the references of every operation.
var sizes = [opEnd - opMacro][2]uint32{
	opMacro - opMacro:        {9, 0},
	opCall - opMacro:         {17, 1},
	opDefer - opMacro:        {1, 0},
	opTransform - opMacro:    {26, 0},
	opPopTransform - opMacro: {1, 0},
	opPushOpacity - opMacro:  {5, 0},
	opPopOpacity - opMacro:   {1, 0},
	opImage - opMacro:        {2, 2},
	opPaint - opMacro:        {1, 0},
	opColor - opMacro:        {5, 0},
	opGradient - opMacro:     {25, 0},
	opPass - opMacro:         {1, 0},
	opPopPass - opMacro:      {1, 0},
	opInput - opMacro:        {1, 1},
	opKeyHint - opMacro:      {2, 1},
	opSave - opMacro:         {5, 0},
	opLoad - opMacro:         {5, 0},
	opAux - opMacro:          {1, 0},
	opClip - opMacro:         {19, 0},
	opPopClip - opMacro:      {1, 0},
	opCursor - opMacro:       {2, 0},
	opPath - opMacro:         {9, 0},
	opStroke - opMacro:       {5, 0},
	opLabel - opMacro:        {1, 1},
	opDesc - opMacro:         {1, 1},
	opClass - opMacro:        {2, 0},
	opSelected - opMacro:     {2, 0},
	opEnabled - opMacro:      {2, 0},
	opAction - opMacro:       {2, 0},
}

// list is the beginning of Gio's list of operations.
type list struct {
	version uint32
	data    []byte
	refs    []any
}

// pc is a place in a list: bytes and references.
type pc [2]uint32

// call is a part of a list that is drawn elsewhere.
type call struct {
	ops      *list
	from, to pc
}

func listOf(o *op.Ops) *list { return (*list)(unsafe.Pointer(&o.Internal)) }

// refList reads a reference to a list, whose type cannot be named here.
func refList(ref any) *list {
	return (*list)((*[2]unsafe.Pointer)(unsafe.Pointer(&ref))[1])
}

func whole(o *list) call {
	return call{o, pc{}, pc{uint32(len(o.data)), uint32(len(o.refs))}}
}

func u32(b []byte) uint32    { return binary.LittleEndian.Uint32(b) }
func number(b []byte) int    { return int(int32(u32(b))) }
func float(b []byte) float32 { return math.Float32frombits(u32(b)) }
func point(b []byte) vec     { return vec{float(b), float(b[4:])} }

// walk gives every operation of c to visit, in the order in which they are drawn.
func (c call) walk(later *[]call, visit func(data []byte, refs []any)) {
	at, postpone := c.from, false
	for at[0] < c.to[0] {
		data, refs := c.ops.data[at[0]:], c.ops.refs[at[1]:]
		size := sizes[data[0]-opMacro]
		next := pc{at[0] + size[0], at[1] + size[1]}
		switch data[0] {
		case opMacro:
			if next = (pc{u32(data[1:]), u32(data[5:])}); next == (pc{}) {
				return // not finished, it has all that follows
			}
		case opDefer:
			postpone = true
		case opAux:
			next = c.to
			visit(data[:c.to[0]-at[0]], nil)
		case opCall:
			inner := call{refList(refs[0]), pc{u32(data[1:]), u32(data[5:])}, pc{u32(data[9:]), u32(data[13:])}}
			if postpone {
				postpone = false
				*later = append(*later, inner)
			} else {
				inner.walk(later, visit)
			}
		default:
			visit(data[:size[0]], refs[:size[1]])
		}
		at = next
	}
}

type vec struct{ x, y float32 }

func (a vec) add(b vec) vec            { return vec{a.x + b.x, a.y + b.y} }
func (a vec) sub(b vec) vec            { return vec{a.x - b.x, a.y - b.y} }
func (a vec) mul(s float32) vec        { return vec{a.x * s, a.y * s} }
func (a vec) length() float32          { return float32(math.Hypot(float64(a.x), float64(a.y))) }
func (a vec) mix(b vec, t float32) vec { return vec{a.x + (b.x-a.x)*t, a.y + (b.y-a.y)*t} }

// affine is a transformation: x' = a x + b y + c, y' = d x + e y + f.
type affine struct{ a, b, c, d, e, f float32 }

var identity = affine{a: 1, e: 1}

func (m affine) at(p vec) vec {
	return vec{m.a*p.x + m.b*p.y + m.c, m.d*p.x + m.e*p.y + m.f}
}

// mul does n first and then m.
func (m affine) mul(n affine) affine {
	return affine{
		m.a*n.a + m.b*n.d, m.a*n.b + m.b*n.e, m.a*n.c + m.b*n.f + m.c,
		m.d*n.a + m.e*n.d, m.d*n.b + m.e*n.e, m.d*n.c + m.e*n.f + m.f,
	}
}

func (m affine) inverse() affine {
	k := 1 / (m.a*m.e - m.b*m.d)
	return affine{
		m.e * k, -m.b * k, (m.b*m.f - m.e*m.c) * k,
		-m.d * k, m.a * k, (m.d*m.c - m.a*m.f) * k,
	}
}

// split gives whole pixels separately, as shapes can be drawn anywhere else
// after moving by those.
func (m affine) split() (affine, image.Point) {
	x, y := floor(m.c), floor(m.f)
	m.c -= x
	m.f -= y
	return m, image.Pt(int(x), int(y))
}

// box is a rectangle that need not be on whole pixels.
type box struct{ min, max vec }

var everywhere = box{vec{-1e6, -1e6}, vec{1e6, 1e6}}

func (m affine) box(b box) box {
	p, q := m.at(b.min), m.at(b.max)
	r, s := m.at(vec{b.max.x, b.min.y}), m.at(vec{b.min.x, b.max.y})
	return box{
		vec{min(p.x, q.x, r.x, s.x), min(p.y, q.y, r.y, s.y)},
		vec{max(p.x, q.x, r.x, s.x), max(p.y, q.y, r.y, s.y)},
	}
}

func (b box) and(c box) box {
	return box{
		vec{max(b.min.x, c.min.x), max(b.min.y, c.min.y)},
		vec{min(b.max.x, c.max.x), min(b.max.y, c.max.y)},
	}
}

func (b box) empty() bool { return b.min.x >= b.max.x || b.min.y >= b.max.y }

func (b box) whole() bool {
	return b.min.x == floor(b.min.x) && b.min.y == floor(b.min.y) && b.max.x == floor(b.max.x) && b.max.y == floor(b.max.y)
}

// pixels is the smallest rectangle of whole pixels with all of b.
func (b box) pixels() image.Rectangle {
	return image.Rect(int(floor(b.min.x)), int(floor(b.min.y)), int(ceil(b.max.x)), int(ceil(b.max.y)))
}

func boxOf(r image.Rectangle) box {
	return box{vec{float32(r.Min.X), float32(r.Min.Y)}, vec{float32(r.Max.X), float32(r.Max.Y)}}
}

func floor(v float32) float32 { return float32(math.Floor(float64(v))) }
func ceil(v float32) float32  { return float32(math.Ceil(float64(v))) }
