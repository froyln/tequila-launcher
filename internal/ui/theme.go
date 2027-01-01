package ui

import (
	"embed"
	"image"
	"image/color"
	"slices"
	"strings"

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
	"golang.org/x/image/font/gofont/gomono"
)

// Colours. The worlds behind the interface bring most of the colour, so the
// interface itself is quiet: dark violet, and gold for one thing at a time.
var (
	ground   = rgb(0x110c17) // the window in the minimal design
	obsidian = rgb(0x191320) // panels, over a world
	hollow   = rgb(0x0d0912) // shading over a world
	stone    = rgb(0x4a4358) // chosen options, ordinary buttons, hovering
	pebble   = rgb(0x2b2535) // fields, quiet surfaces
	white    = rgb(0xffffff)
	mist     = rgb(0xb4adc2) // secondary text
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
	{"amethyst", "Amethyst", rgb(0xc9a0ff)}, {"redstone", "Redstone", rgb(0xff7d6b)}, {"lime", "Lime", rgb(0x93dc5c)},
	{"pink", "Pink", rgb(0xff8fc7)},
}

// shades are what the user can choose for the background and all surfaces on it.
// Of each colour only the hue counts, as how bright a surface is stays the same.
// The first one is the colours above as they are.
var shades = []accent{
	{"", "Violet", rgb(0x85759f)}, {"black", "Black", rgb(0x000000)}, {"graphite", "Graphite", rgb(0x86888e)}, {"ocean", "Ocean", rgb(0x5a83b8)},
	{"forest", "Forest", rgb(0x64926f)}, {"ember", "Ember", rgb(0xa97363)}, {"pink", "Pink", rgb(0xb8698f)},
}

// Text sizes.
const (
	small   = unit.Sp(13)
	body    = unit.Sp(15)
	label   = unit.Sp(15) // buttons, field names
	heading = unit.Sp(19) // panel titles
	title   = unit.Sp(26) // page titles
)

const (
	regular = font.Normal
	medium  = font.Medium
)

// px is the width of lines.
const px = unit.Dp(2)

// lift sets the colours of all surfaces in one of the shades. It makes cards
// stand out where the background is plain, as there is no picture around them.
func lift(plain bool, shade string) {
	white, umber, brick, blush = rgb(0xffffff), rgb(0x331a05), rgb(0xb93a34), rgb(0xffa79c)
	ground, hollow, mist = rgb(0x110c17), rgb(0x0d0912), rgb(0xb4adc2)
	obsidian, pebble, stone, dialogFace = rgb(0x191320), rgb(0x2b2535), rgb(0x4a4358), rgb(0x241e2d)
	if plain {
		obsidian, pebble, stone, dialogFace = rgb(0x231c2d), rgb(0x352d42), rgb(0x544c64), rgb(0x2d2539)
	}
	i := slices.IndexFunc(shades, func(s accent) bool { return s.id == shade })
	if i <= 0 {
		return
	}
	for _, c := range []*color.NRGBA{&ground, &hollow, &obsidian, &pebble, &stone, &dialogFace} {
		*c = tinted(*c, shades[i].color)
	}
	mist = tinted(mist, shift(shades[i].color, 0.75)) // text has only a touch of it
}

// tinted gives a colour the hue of another one, and keeps how bright it is.
// Black has no hue, and makes dark colours darker instead.
func tinted(c, hue color.NRGBA) color.NRGBA {
	bright := func(c color.NRGBA) float32 { return 0.3*float32(c.R) + 0.59*float32(c.G) + 0.11*float32(c.B) }
	l, h := bright(c), bright(hue)
	if h == 0 {
		v := uint8(max(l-14, 0))
		return color.NRGBA{R: v, G: v, B: v, A: c.A}
	}
	f := func(v uint8) uint8 { return uint8(min(float32(v)*l/h+0.5, 255)) }
	return color.NRGBA{R: f(hue.R), G: f(hue.G), B: f(hue.B), A: c.A}
}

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
	faces  []font.FontFace
	own    int             // how many of the faces are embedded, before those of the system
	font   string          // that of the theme in use, or empty for Barlow
	extra  []font.FontFace // the faces of that font, loaded only while in use
	scroll material.Theme
	// covered is set while a dialog or menu is open. Controls beneath it are
	// out of reach, but should not look switched off.
	covered bool

	// For need.
	code      string                   // language the fonts of the system are for
	letters   map[rune]bool            // those that need no search any more
	searching bool                     // whether a search is going on
	async     func(work func() func()) // nil to search at once
}

// typefaces are the fonts of themes. Letters that they lack come from Barlow.
var typefaces = map[string]font.Typeface{"": "Barlow", "mono": "Mono, Barlow", "pixel": "Pixel, Barlow"}

func (t *theme) face(w font.Weight) font.Font {
	return font.Font{Typeface: typefaces[t.font], Weight: w}
}

// setFont changes to one of themes.Fonts. One that cannot be read leaves Barlow.
func (t *theme) setFont(name string) {
	if name == "barlow" {
		name = ""
	}
	if name == t.font {
		return
	}
	t.font, t.extra = name, nil
	var data []byte
	var family font.Typeface
	switch name {
	case "mono":
		data, family = gomono.TTF, "Mono"
	case "pixel":
		data, _ = fontFiles.ReadFile("fonts/Pixel.ttf")
		family = "Pixel"
	}
	if parsed, err := opentype.ParseCollection(data); err == nil {
		for _, f := range parsed {
			for _, w := range []font.Weight{regular, medium} { // it has one for both
				t.extra = append(t.extra, font.FontFace{Font: font.Font{Typeface: family, Weight: w}, Face: f.Face})
			}
		}
	}
	t.reshape()
}

// fit widens what has a fixed width, as the fonts of themes are wider.
func (t *theme) fit(d unit.Dp) unit.Dp {
	if t.font != "" {
		return d * 5 / 4
	}
	return d
}

// reshape makes the shaper anew after the fonts have changed.
func (t *theme) reshape() {
	faces := append(t.faces[:len(t.faces):len(t.faces)], t.extra...)
	t.shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(faces))
}

func newTheme() (*theme, error) {
	var faces []font.FontFace
	for _, name := range []string{"Barlow-Regular", "Barlow-Medium"} {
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
		shaper: text.NewShaper(text.NoSystemFonts(), text.WithCollection(faces)),
		faces:  faces,
		own:    len(faces),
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
		s := plain(s)
		t.need(s)
		l := widget.Label{MaxLines: n, LineHeightScale: 1.3}
		return l.Layout(gtx, t.shaper, t.face(w), size, s, brush(gtx, c))
	}
}

// strong returns a widget drawing one line for names, titles and buttons.
func (t *theme) strong(size unit.Sp, c color.NRGBA, s string) layout.Widget {
	return t.strongs(text.Start, 1, size, c, s)
}

// strongs is strong with up to n lines.
func (t *theme) strongs(to text.Alignment, n int, size unit.Sp, c color.NRGBA, s string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		s := plain(s)
		t.need(s)
		l := widget.Label{Alignment: to, MaxLines: n, LineHeightScale: 1.2}
		return l.Layout(gtx, t.shaper, t.face(medium), size, s, brush(gtx, c))
	}
}

// plain leaves out emoji. Most systems only have them in a format that Gio
// cannot draw, and would show boxes.
func plain(s string) string {
	odd := func(r rune) bool {
		return r >= 0x1f000 && r < 0x20000 || r >= 0x2600 && r < 0x27c0 || r >= 0x2b00 && r < 0x2c00 ||
			r >= 0xfe00 && r < 0xfe10 || r >= 0xe0000 && r < 0xe0080
	}
	if strings.IndexFunc(s, odd) < 0 {
		return s
	}
	var out []rune
	after := false // an emoji, which the joiner then belongs to
	for _, r := range s {
		if odd(r) || after && r == 0x200d {
			after = true
			continue
		}
		if after && r == ' ' && (len(out) == 0 || out[len(out)-1] == ' ') {
			continue
		}
		after = false
		out = append(out, r)
	}
	return string(out)
}

// list draws a scrolling list that lays out only the visible elements.
func (t *theme) list(gtx layout.Context, l *widget.List, n int, el layout.ListElement) layout.Dimensions {
	l.Axis = layout.Vertical
	s := material.List(&t.scroll, l)
	s.Indicator.CornerRadius = unit.Dp(min(cornerControls, 3))
	s.Indicator.MinorWidth = 6
	s.Indicator.Color = stone
	if worn != nil { // or it could be lost on a light panel
		s.Indicator.Color, s.Indicator.HoverColor = alpha(mist, 0x90), mist
	}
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

// radius is how round something is: controls a little, larger things more.
func radius(gtx layout.Context, size image.Point) int {
	r := gtx.Dp(unit.Dp(cornerCards))
	if size.Y <= gtx.Dp(60) {
		r = gtx.Dp(unit.Dp(cornerControls))
	}
	return min(r, size.X/2, size.Y/2)
}

// round is the shape of controls, cards and pictures.
func round(gtx layout.Context, r image.Rectangle) clip.RRect {
	return clip.UniformRRect(r, radius(gtx, r.Size()))
}

func rounded(gtx layout.Context, r image.Rectangle) clip.Op { return outline(round(gtx, r)) }

// outlines are the shapes that were drawn before. Gio keeps what it made for the
// graphics card of a path, but only knows one again that was recorded once and
// not anew for every frame.
var outlines = map[clip.RRect]clip.PathSpec{}

func outlineOf(rr clip.RRect) clip.PathSpec {
	p, ok := outlines[rr]
	if !ok {
		if len(outlines) > 400 { // many sizes, as of a window that is being resized
			clear(outlines)
		}
		p = rr.Path(new(op.Ops))
		outlines[rr] = p
	}
	return p
}

func outline(rr clip.RRect) clip.Op {
	if rr == (clip.RRect{Rect: rr.Rect}) {
		return clip.Rect(rr.Rect).Op() // much cheaper than a path
	}
	return clip.Outline{Path: outlineOf(rr)}.Op()
}

// border is a line along the edge of a shape, half of it on each side.
func border(rr clip.RRect, width int) clip.Op {
	return clip.Stroke{Path: outlineOf(rr), Width: float32(width)}.Op()
}

// sheet fills a rounded rectangle.
func sheet(gtx layout.Context, c color.NRGBA, r image.Rectangle) {
	paint.FillShape(gtx.Ops, c, rounded(gtx, r))
}

// frame draws a rounded border just inside r. It marks what is selected or
// has the keyboard. Nothing else has a border.
func frame(gtx layout.Context, c color.NRGBA, r image.Rectangle) {
	w := gtx.Dp(px)
	paint.FillShape(gtx.Ops, c, border(clip.UniformRRect(r.Inset(w/2), max(radius(gtx, r.Size())-w/2, 0)), w))
}

// panel draws w on a dark sheet that lets a little of the world through.
func panel(gtx layout.Context, w layout.Widget) layout.Dimensions {
	m := op.Record(gtx.Ops)
	d := w(gtx)
	call := m.Stop()
	r := image.Rectangle{Max: d.Size}
	defer rounded(gtx, r).Push(gtx.Ops).Pop()
	fill(gtx, alpha(obsidian, opacity(0xf5)), r)
	call.Add(gtx.Ops)
	return d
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
