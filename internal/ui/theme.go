package ui

import (
	"embed"
	"image"
	"image/color"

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

// Colours. The palette comes from a blue agave field and aged tequila.
var (
	agave    = rgb(0x17323a) // window
	field    = rgb(0x1f3f47) // sidebar, panels
	leaf     = rgb(0x2b525b) // inputs, hover, selection
	stem     = rgb(0x46737b) // outlines
	salt     = rgb(0xf6f2e7) // text
	ash      = rgb(0xaec5c4) // secondary text
	reposado = rgb(0xeda93b) // main action, focus
	amber    = rgb(0xf7c062) // main action, hovered
	ink      = rgb(0x14262b) // text on reposado
	clay     = rgb(0xff9b82) // errors, destructive text
	scrim    = color.NRGBA{R: 0x0a, G: 0x18, B: 0x1c, A: 0xb8}
)

// Type scale.
const (
	small   = unit.Sp(13)
	body    = unit.Sp(15)
	heading = unit.Sp(19)
	title   = unit.Sp(28)
)

const (
	regular  = font.Normal
	medium   = font.Medium
	semibold = font.SemiBold
)

// radius rounds controls. Tiles and icons stay square, like blocks.
const radius = unit.Dp(4)

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

//go:embed fonts/*.ttf
var fontFiles embed.FS

// theme holds what is needed to draw text and scrollbars.
type theme struct {
	shaper *text.Shaper
	scroll material.Theme
}

func newTheme() (*theme, error) {
	var faces []font.FontFace
	for _, name := range []string{"Regular", "Medium", "SemiBold"} {
		data, err := fontFiles.ReadFile("fonts/Barlow-" + name + ".ttf")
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
		scroll: material.Theme{Palette: material.Palette{Fg: ash, Bg: agave}, FingerSize: 38},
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

// list draws a scrolling list that lays out only the visible elements.
func (t *theme) list(gtx layout.Context, l *widget.List, n int, el layout.ListElement) layout.Dimensions {
	l.Axis = layout.Vertical
	return material.List(&t.scroll, l).Layout(gtx, n, el)
}

func brush(gtx layout.Context, c color.NRGBA) op.CallOp {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	return m.Stop()
}

func fill(gtx layout.Context, c color.NRGBA, size image.Point, r unit.Dp) {
	rr := clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(r))
	paint.FillShape(gtx.Ops, c, rr.Op(gtx.Ops))
}

func outline(gtx layout.Context, c color.NRGBA, size image.Point, r, width unit.Dp) {
	w := gtx.Dp(width)
	rect := image.Rectangle{Max: size}.Inset(w / 2)
	rr := clip.UniformRRect(rect, gtx.Dp(r))
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: rr.Path(gtx.Ops), Width: float32(w)}.Op())
}

// surface draws w on a filled background.
func surface(gtx layout.Context, c color.NRGBA, r unit.Dp, w layout.Widget) layout.Dimensions {
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		fill(gtx, c, gtx.Constraints.Min, r)
		return layout.Dimensions{Size: gtx.Constraints.Min}
	}, w)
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
