package ui

import (
	"embed"
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// Colours. The worlds behind the interface bring most of the colour, so the
// interface itself is obsidian, stone and one gold.
var (
	obsidian = rgb(0x191320) // panels, over a world
	hollow   = rgb(0x0d0912) // slots, inputs, outlines
	stone    = rgb(0x5b5568) // ordinary buttons
	pebble   = rgb(0x3a3447) // quiet surfaces, unselected choices
	white    = rgb(0xffffff)
	mist     = rgb(0xcfc8dc) // secondary text
	gold     = rgb(0xffbe3b) // the main action, selection
	umber    = rgb(0x331a05) // text on gold
	brick    = rgb(0xb93a34) // destructive buttons
	blush    = rgb(0xffa79c) // errors
)

// accent is a colour that can stand in for the gold.
type accent struct {
	id, name string
	color    color.NRGBA
}

var accents = []accent{
	{"", "Gold", rgb(0xffbe3b)}, {"emerald", "Emerald", rgb(0x4fe07f)}, {"diamond", "Diamond", rgb(0x62e0e8)},
	{"amethyst", "Amethyst", rgb(0xc9a0ff)}, {"redstone", "Redstone", rgb(0xff7d6b)},
}

// Text sizes. Headings use the pixel face, everything else is Barlow.
const (
	small   = unit.Sp(13)
	body    = unit.Sp(15)
	label   = unit.Sp(20) // pixel face: buttons, tabs, field names
	heading = unit.Sp(26) // pixel face: card and panel titles
	title   = unit.Sp(40) // pixel face: page titles
)

const (
	regular = font.Normal
	medium  = font.Medium
)

// px is the size of one interface pixel. Bevels, notches, icons and shadows
// are all built from it.
const px = unit.Dp(2)

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

func alpha(c color.NRGBA, a uint8) color.NRGBA {
	c.A = a
	return c
}

// shift lightens a colour for positive amounts and darkens it for negative.
func shift(c color.NRGBA, amount float32) color.NRGBA {
	to := float32(255)
	if amount < 0 {
		to, amount = 0, -amount
	}
	f := func(v uint8) uint8 { return uint8(float32(v) + (to-float32(v))*amount) }
	return color.NRGBA{R: f(c.R), G: f(c.G), B: f(c.B), A: c.A}
}

//go:embed fonts/*.ttf
var fontFiles embed.FS

// theme holds what is needed to draw text and scrollbars.
type theme struct {
	shaper *text.Shaper
	scroll material.Theme
	// covered is set while a dialog or menu is open. Controls beneath it are
	// out of reach, but should not look switched off.
	covered bool
}

func newTheme() (*theme, error) {
	var faces []font.FontFace
	for _, name := range []string{"Barlow-Regular", "Barlow-Medium", "Jersey15-Regular"} {
		data, err := fontFiles.ReadFile("fonts/" + name + ".ttf")
		if err != nil {
			return nil, err
		}
		f, err := opentype.ParseCollection(data)
		if err != nil {
			return nil, err
		}
		faces = append(faces, f...)
	}
	return &theme{
		shaper: text.NewShaper(text.WithCollection(faces)),
		scroll: material.Theme{Palette: material.Palette{Fg: mist, Bg: obsidian}, FingerSize: 38},
	}, nil
}

// text returns a widget drawing one line, shortened with an ellipsis.
func (t *theme) text(size unit.Sp, w font.Weight, c color.NRGBA, s string) layout.Widget {
	return t.lines(1, size, w, c, s)
}

// lines returns a widget drawing up to n lines. Zero means no limit.
func (t *theme) lines(n int, size unit.Sp, w font.Weight, c color.NRGBA, s string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		l := widget.Label{MaxLines: n, LineHeightScale: 1.3}
		return l.Layout(gtx, t.shaper, font.Font{Typeface: "Barlow", Weight: w}, size, s, brush(gtx, c))
	}
}

// lit is text for use directly on a picture. The shadow keeps it readable.
func (t *theme) lit(size unit.Sp, c color.NRGBA, s string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		for _, d := range []image.Point{{X: 1, Y: 1}, {X: 0, Y: 2}} {
			off := op.Offset(image.Pt(d.X*gtx.Dp(1), d.Y*gtx.Dp(1))).Push(gtx.Ops)
			t.text(size, medium, alpha(hollow, 0xc0), s)(gtx)
			off.Pop()
		}
		return t.text(size, medium, c, s)(gtx)
	}
}

// pixel returns a widget drawing one line in the pixel face.
func (t *theme) pixel(size unit.Sp, c color.NRGBA, s string) layout.Widget {
	return t.pixels(1, size, c, s)
}

// pixels is pixel with up to n lines. Light text gets a hard shadow, which
// keeps it readable on top of a world.
func (t *theme) pixels(n int, size unit.Sp, c color.NRGBA, s string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		draw := func(gtx layout.Context, c color.NRGBA) layout.Dimensions {
			l := widget.Label{MaxLines: n, LineHeightScale: 0.86}
			return l.Layout(gtx, t.shaper, font.Font{Typeface: "Jersey 15"}, size, s, brush(gtx, c))
		}
		if c != umber && c.A > 0 {
			d := max(gtx.Sp(size)/16, 1)
			off := op.Offset(image.Pt(d, d)).Push(gtx.Ops)
			draw(gtx, alpha(hollow, 0xb0))
			off.Pop()
		}
		return draw(gtx, c)
	}
}

// list draws a scrolling list that lays out only the visible elements.
func (t *theme) list(gtx layout.Context, l *widget.List, n int, el layout.ListElement) layout.Dimensions {
	l.Axis = layout.Vertical
	s := material.List(&t.scroll, l)
	s.Indicator.CornerRadius = 0
	s.Indicator.MinorWidth = 3 * px
	return s.Layout(gtx, n, el)
}

func brush(gtx layout.Context, c color.NRGBA) op.CallOp {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	return m.Stop()
}

func fill(gtx layout.Context, c color.NRGBA, r image.Rectangle) {
	paint.FillShape(gtx.Ops, c, clip.Rect(r).Op())
}

// notched is a rectangle with one interface pixel missing from each corner.
func notched(gtx layout.Context, r image.Rectangle) clip.Op {
	n := float32(gtx.Dp(px))
	x0, y0, x1, y1 := float32(r.Min.X), float32(r.Min.Y), float32(r.Max.X), float32(r.Max.Y)
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(x0+n, y0))
	for _, q := range []f32.Point{
		{X: x1 - n, Y: y0}, {X: x1 - n, Y: y0 + n}, {X: x1, Y: y0 + n},
		{X: x1, Y: y1 - n}, {X: x1 - n, Y: y1 - n}, {X: x1 - n, Y: y1},
		{X: x0 + n, Y: y1}, {X: x0 + n, Y: y1 - n}, {X: x0, Y: y1 - n},
		{X: x0, Y: y0 + n}, {X: x0 + n, Y: y0 + n},
	} {
		p.LineTo(q)
	}
	p.Close()
	return clip.Outline{Path: p.End()}.Op()
}

// frame draws a square border just inside r.
func frame(gtx layout.Context, c color.NRGBA, r image.Rectangle, w int) {
	fill(gtx, c, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+w))
	fill(gtx, c, image.Rect(r.Min.X, r.Max.Y-w, r.Max.X, r.Max.Y))
	fill(gtx, c, image.Rect(r.Min.X, r.Min.Y+w, r.Min.X+w, r.Max.Y-w))
	fill(gtx, c, image.Rect(r.Max.X-w, r.Min.Y+w, r.Max.X, r.Max.Y-w))
}

// bevel draws a raised block, or a pushed-in one, with a dark outline.
func bevel(gtx layout.Context, c color.NRGBA, size image.Point, pressed bool) {
	w := gtx.Dp(px)
	paint.FillShape(gtx.Ops, hollow, notched(gtx, image.Rectangle{Max: size}))
	in := image.Rectangle{Max: size}.Inset(w)
	fill(gtx, c, in)
	light, dark := shift(c, 0.35), shift(c, -0.35)
	if pressed {
		light, dark = dark, c
	}
	fill(gtx, light, image.Rect(in.Min.X, in.Min.Y, in.Max.X, in.Min.Y+w))
	fill(gtx, light, image.Rect(in.Min.X, in.Min.Y, in.Min.X+w, in.Max.Y))
	fill(gtx, dark, image.Rect(in.Min.X, in.Max.Y-2*w, in.Max.X, in.Max.Y))
	fill(gtx, dark, image.Rect(in.Max.X-w, in.Min.Y+w, in.Max.X, in.Max.Y))
}

// panel draws w on a dark sheet that lets a little of the world through.
func panel(gtx layout.Context, w layout.Widget) layout.Dimensions {
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		size := gtx.Constraints.Min
		paint.FillShape(gtx.Ops, alpha(obsidian, 0xf5), notched(gtx, image.Rectangle{Max: size}))
		return layout.Dimensions{Size: size}
	}, w)
}

// fade fills r with a colour that disappears between two points.
func fade(gtx layout.Context, c color.NRGBA, r image.Rectangle, from, to image.Point) {
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	paint.LinearGradientOp{
		Stop1: layout.FPt(from), Color1: c,
		Stop2: layout.FPt(to), Color2: alpha(c, 0),
	}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// cover draws an image so that it fills size, cropping what does not fit.
func cover(gtx layout.Context, img paint.ImageOp, size image.Point) layout.Dimensions {
	return coverAt(gtx, img, size, 0.5)
}

// landmark is how far across a world its main building stands.
const landmark = 0.76

// coverAt is cover with control over which part of the width stays visible.
func coverAt(gtx layout.Context, img paint.ImageOp, size image.Point, focus float32) layout.Dimensions {
	src := img.Size()
	if src.X == 0 || src.Y == 0 {
		return layout.Dimensions{Size: size}
	}
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	scale := max(float32(size.X)/float32(src.X), float32(size.Y)/float32(src.Y))
	w, h := float32(src.X)*scale, float32(src.Y)*scale
	left := min(max(float32(size.X)/2-w*focus, float32(size.X)-w), 0)
	off := f32.Pt(left, (float32(size.Y)-h)/2)
	defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(scale, scale)).Offset(off)).Push(gtx.Ops).Pop()
	img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}

// Layout shorthands.

func pad(v, h unit.Dp, w layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: v, Bottom: v, Left: h, Right: h}.Layout(gtx, w)
	}
}

func gap(d unit.Dp) layout.FlexChild {
	return layout.Rigid(layout.Spacer{Width: d, Height: d}.Layout)
}

func width(d unit.Dp, w layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		x := min(gtx.Dp(d), gtx.Constraints.Max.X)
		gtx.Constraints.Min.X, gtx.Constraints.Max.X = x, x
		return w(gtx)
	}
}

func column(gtx layout.Context, children ...layout.FlexChild) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func row(gtx layout.Context, children ...layout.FlexChild) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}
