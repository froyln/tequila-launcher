//go:build linux || windows

package soft

import (
	"bytes"
	"image"
	"image/color"
	"math/rand"
	"reflect"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// TestLayout fails if Gio keeps its operations in another way than we read them.
func TestLayout(t *testing.T) {
	theirs, _ := reflect.TypeOf(op.Ops{}).FieldByName("Internal")
	if theirs.Offset != 0 {
		t.Error("the list is not at the start")
	}
	ours := reflect.TypeOf(list{})
	for i := range ours.NumField() {
		a, b := theirs.Type.Field(i), ours.Field(i)
		if a.Name != b.Name || a.Offset != b.Offset || a.Type.Kind() != b.Type.Kind() {
			t.Errorf("field %d is %s and not %s", i, a.Name, b.Name)
		}
	}
}

var (
	red   = color.NRGBA{R: 255, A: 255}
	green = color.NRGBA{G: 255, A: 255}
	blue  = color.NRGBA{B: 255, A: 255}
)

func draw(o *op.Ops, size image.Point, swap bool) *image.RGBA {
	var p Painter
	return p.onto(image.NewRGBA(image.Rectangle{Max: size}), o, swap)
}

func (p *Painter) onto(img *image.RGBA, o *op.Ops, swap bool) *image.RGBA {
	areas := p.Frame(o, img.Rect.Size())
	p.Paint(&Canvas{Pix: img.Pix, Stride: img.Stride, Rect: img.Rect, Swap: swap}, areas)
	return img
}

// pair is a picture with a red and a blue half.
func pair(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		if i/4%w < w/2 {
			img.Pix[i] = 255
		} else {
			img.Pix[i+2] = 255
		}
		img.Pix[i+3] = 255
	}
	return img
}

func TestDraw(t *testing.T) {
	o := new(op.Ops)
	paint.Fill(o, color.NRGBA{A: 255})
	paint.FillShape(o, red, clip.Rect(image.Rect(10, 10, 20, 20)).Op())
	// Half of a pixel is half of the light.
	half := op.Affine(f32.AffineId().Offset(f32.Pt(30.5, 10))).Push(o)
	paint.FillShape(o, red, clip.Rect(image.Rect(0, 0, 10, 10)).Op())
	half.Pop()
	paint.FillShape(o, green, clip.UniformRRect(image.Rect(50, 10, 90, 50), 10).Op(o))
	paint.FillShape(o, blue, clip.Stroke{Path: clip.UniformRRect(image.Rect(50, 10, 90, 50), 10).Path(o), Width: 2}.Op())
	// Two that overlap are as one if both are see-through together.
	l := paint.PushOpacity(o, 0.5)
	paint.FillShape(o, red, clip.Rect(image.Rect(10, 60, 30, 80)).Op())
	paint.FillShape(o, green, clip.Rect(image.Rect(20, 60, 40, 80)).Op())
	l.Pop()
	// Drawn last, other than where it is written.
	m := op.Record(o)
	paint.FillShape(o, blue, clip.Rect(image.Rect(100, 10, 110, 20)).Op())
	op.Defer(o, m.Stop())
	paint.FillShape(o, red, clip.Rect(image.Rect(100, 10, 110, 20)).Op())

	at := op.Offset(image.Pt(50, 60)).Push(o)
	paint.NewImageOp(pair(20, 20)).Add(o)
	paint.PaintOp{}.Add(o)
	at.Pop()
	flip := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(-8, 8)).Offset(f32.Pt(116, 60))).Push(o)
	paint.NewImageOp(pair(4, 4)).Add(o)
	paint.PaintOp{}.Add(o)
	flip.Pop()
	g := clip.Rect(image.Rect(0, 100, 120, 120)).Push(o)
	paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: red, Stop2: f32.Pt(120, 0), Color2: blue}.Add(o)
	paint.PaintOp{}.Add(o)
	g.Pop()

	img := draw(o, image.Pt(120, 120), false)
	for _, c := range []struct {
		x, y int
		want [3]int
	}{
		{5, 5, [3]int{}}, {10, 10, [3]int{255, 0, 0}}, {20, 19, [3]int{}},
		{30, 15, [3]int{188, 0, 0}}, {31, 15, [3]int{255, 0, 0}}, {40, 15, [3]int{188, 0, 0}},
		{50, 10, [3]int{}}, {70, 30, [3]int{0, 255, 0}}, {70, 9, [3]int{0, 0, 255}}, {70, 10, [3]int{0, 0, 255}}, {70, 11, [3]int{0, 255, 0}},
		{15, 70, [3]int{188, 0, 0}}, {25, 70, [3]int{0, 188, 0}}, {35, 70, [3]int{0, 188, 0}},
		{105, 15, [3]int{0, 0, 255}},
		{59, 70, [3]int{255, 0, 0}}, {60, 70, [3]int{0, 0, 255}},
		{88, 70, [3]int{0, 0, 255}}, {112, 70, [3]int{255, 0, 0}},
		{0, 110, [3]int{254, 0, 12}}, {60, 110, [3]int{187, 0, 188}}, {119, 110, [3]int{12, 0, 254}},
	} {
		got := img.RGBAAt(c.x, c.y)
		for i, v := range [3]uint8{got.R, got.G, got.B} {
			if d := int(v) - c.want[i]; d < -3 || d > 3 {
				t.Errorf("at %d, %d is %v and not %v", c.x, c.y, got, c.want)
				break
			}
		}
	}
	swapped := draw(o, image.Pt(120, 120), true)
	swapRow(swapped.Pix, swapped.Pix)
	if !bytes.Equal(swapped.Pix, img.Pix) {
		t.Error("looks different if blue comes first")
	}
}

func TestStored(t *testing.T) {
	for i, v := range light {
		if int(store[v>>3]) != i {
			t.Errorf("%d comes back as %d", i, store[v>>3])
		}
	}
}

// TestChanges draws frames over each other, each with a few differences, and
// expects the same as when all is drawn.
func TestChanges(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	size := image.Pt(700, 300)
	small, large := paint.NewImageOp(pair(8, 8)), paint.NewImageOp(pair(60, 40))
	type thing struct {
		kind, x, y, w, h int
		c                color.NRGBA
	}
	any := func() thing {
		return thing{r.Intn(6), r.Intn(size.X) - 50, r.Intn(size.Y) - 50, 1 + r.Intn(200), 1 + r.Intn(120), color.NRGBA{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(255 - r.Intn(2)*r.Intn(256))}}
	}
	things := []thing{{kind: 5}}
	for range 25 {
		things = append(things, any())
	}
	var p Painter
	kept := image.NewRGBA(image.Rectangle{Max: size})
	o := new(op.Ops)
	for frame := range 150 {
		for range r.Intn(4) {
			i := 1 + r.Intn(len(things)-1)
			switch r.Intn(4) {
			case 0:
				things[i] = any()
			case 1:
				things[i].y += 3
			case 2:
				j := 1 + r.Intn(len(things)-1)
				things[i], things[j] = things[j], things[i]
			case 3:
				things[0].w = r.Intn(2)
			}
		}
		o.Reset()
		for _, v := range things {
			box := image.Rect(0, 0, v.w, v.h)
			at := op.Offset(image.Pt(v.x, v.y)).Push(o)
			switch v.kind {
			case 0:
				paint.FillShape(o, v.c, clip.Rect(box).Op())
			case 1:
				paint.FillShape(o, v.c, clip.UniformRRect(box, min(v.w, v.h)/3).Op(o))
			case 2:
				c := clip.UniformRRect(box, min(v.w, v.h)/4).Push(o)
				large.Add(o)
				paint.PaintOp{}.Add(o)
				c.Pop()
			case 3:
				l := paint.PushOpacity(o, float32(v.c.R)/255)
				paint.FillShape(o, v.c, clip.Ellipse(box).Op(o))
				paint.FillShape(o, red, clip.Rect(box.Inset(5)).Op())
				l.Pop()
			case 4:
				c := clip.Rect(box).Push(o)
				paint.LinearGradientOp{Stop2: f32.Pt(0, float32(v.h)), Color1: v.c, Color2: blue}.Add(o)
				paint.PaintOp{}.Add(o)
				c.Pop()
			case 5: // the backdrop
				s := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(float32(size.X+v.w)/8, float32(size.Y)/8))).Push(o)
				small.Add(o)
				paint.PaintOp{}.Add(o)
				s.Pop()
			}
			at.Pop()
		}
		if frame%40 == 39 {
			p.Forget()
		}
		p.onto(kept, o, false)
		if all := draw(o, size, false); !bytes.Equal(all.Pix, kept.Pix) {
			t.Fatalf("frame %d looks different than when all of it is drawn", frame)
		}
	}
}

// TestLanes compares the functions with and without C.
func TestLanes(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	random := func(n int) []byte {
		b := make([]byte, n)
		r.Read(b)
		return b
	}
	for range 200 {
		n := 4 * (1 + r.Intn(40))
		a, b := random(n), random(n)
		shares := []uint16{uint16(r.Intn(257)), 0, 256}
		x, y := make([]byte, 3*n+24), make([]byte, 3*n+24)
		between(x, n+8, a, b, shares)
		goBetween(y, n+8, a, b, shares)
		if !bytes.Equal(x, y) {
			t.Fatal("between differs")
		}
		k := uint32(r.Intn(257))
		x, y = bytes.Clone(a), bytes.Clone(a)
		over(x, b, k)
		goOver(y, b, k)
		if !bytes.Equal(x, y) {
			t.Fatal("over differs")
		}
		swapRow(x, b)
		goSwapRow(y, b)
		if !bytes.Equal(x, y) || x[0] != b[2] || x[3] != b[3] {
			t.Fatal("swapRow differs")
		}
		across := make([]weight, n/4)
		for i := range across {
			from := r.Intn(n / 4)
			across[i] = weight{from: int32(from), to: int32(min(from+1, n/4-1)), first: uint32(r.Intn(65537))}
		}
		widen(x, a, across)
		goWiden(y, a, across)
		if !bytes.Equal(x, y) {
			t.Fatal("widen differs")
		}
	}
}

// TestPace: one frame is shown at once, and many as often as the screen.
func TestPace(t *testing.T) {
	var p pace
	begun := time.Now()
	p.wait(100)
	if d := time.Since(begun); d > 5*time.Millisecond {
		t.Error("the first frame waited", d)
	}
	for range 10 {
		p.wait(100)
	}
	if d := time.Since(begun); d < 95*time.Millisecond {
		t.Error("10 frames of 10 ms took", d)
	}
}
