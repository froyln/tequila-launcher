package ui

// What a theme changes: colours, corners, the shape of buttons and fields, the
// font and the picture behind the pages.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"slices"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/themes"
)

// What the theme in use says besides colours. wear sets all of them.
var (
	worn           *themes.Theme // nil for the launcher's own look
	cornerControls float32       = 8
	cornerCards    float32       = 12
	cardEdge       float32       = 14 // of the panel
	buttonStyle                  = "flat"
	fontName                     = "barlow"
)

// dress paints everything in a theme, or with nil in the launcher's own look.
func (a *App) dress(t *themes.Theme) {
	gold = accents[max(slices.IndexFunc(accents, func(c accent) bool { return c.id == a.settings.Accent }), 0)].color
	lift(a.minimal() || a.settings.Plain, a.settings.Shade)
	wear(t)
}

// wear puts a theme over the colours of lift.
func wear(t *themes.Theme) {
	worn = t
	cornerControls, cornerCards, cardEdge, buttonStyle, fontName = 8, 12, 14, "flat", "barlow"
	if t == nil {
		return
	}
	c := t.Colors
	for to, from := range map[*color.NRGBA]themes.Color{
		&ground: c.Window, &obsidian: c.Panel, &pebble: c.Field, &stone: c.Button, &dialogFace: c.Dialog, &hollow: c.Shade,
		&white: c.Text, &mist: c.Muted, &gold: c.Accent, &umber: c.OnAccent, &brick: c.Danger, &blush: c.Error,
	} {
		*to = color.NRGBA(from)
	}
	cornerControls, cornerCards, cardEdge = t.Corners.Controls, t.Corners.Cards, t.Corners.Cards
	buttonStyle, fontName = t.Buttons, t.Font
}

// current is the look that is on, as a theme.
func current() themes.Theme {
	c := func(v color.NRGBA) themes.Color { return themes.Color(v) }
	t := themes.Theme{Format: themes.Format, Version: 1, Buttons: buttonStyle, Font: fontName, Opacity: 1, Colors: themes.Colors{
		Window: c(ground), Panel: c(obsidian), Field: c(pebble), Button: c(stone), Dialog: c(dialogFace), Shade: c(hollow),
		Text: c(white), Muted: c(mist), Accent: c(gold), OnAccent: c(umber), Danger: c(brick), Error: c(blush),
	}}
	t.Corners.Controls, t.Corners.Cards = cornerControls, cornerCards
	return t
}

// loadLook reads the theme in use before the first frame. Without it the
// launcher has its own look, and the choice stays, as the file may be mended.
func (a *App) loadLook() {
	id := a.settings.Theme
	if id == "" {
		return
	}
	t, err := themes.Load(a.dir, id)
	if err != nil {
		a.fail(lang.T("The theme %s cannot be used, so Tequila has its own look. %s", id, sentence(err)))
		return
	}
	a.look = &t
}

// wearTheme changes the theme in use, with nil for the own look. The layout
// that a theme names is set once, and the own look brings back the one before.
func (a *App) wearTheme(t *themes.Theme) {
	s, old := &a.settings, a.look
	if t == nil {
		if b := s.BeforeTheme; b != nil {
			s.Design, s.Tabs, s.Tiles, s.Panel, s.BeforeTheme = b.Design, b.Tabs, b.Tiles, b.Panel, nil
		}
		s.Theme = ""
	} else {
		if s.BeforeTheme == nil {
			s.BeforeTheme = &core.Layout{Design: s.Design, Tabs: s.Tabs, Tiles: s.Tiles, Panel: s.Panel}
		}
		// The same one again leaves what the user has changed since.
		if old == nil || old.ID != t.ID || old.Layout != t.Layout {
			for to, v := range map[*string]string{&s.Design: t.Layout.Design, &s.Tabs: t.Layout.Tabs, &s.Tiles: t.Layout.Tiles, &s.Panel: t.Layout.Panel} {
				if v != "" {
					*to = v
				}
			}
		}
		s.Theme = t.ID
	}
	a.look = t
	a.lookTurn++
	a.saveSettings()
	a.invalidate()
}

// bright reports whether a colour is a light one.
func bright(c color.NRGBA) bool {
	return 3*int(c.R)+6*int(c.G)+int(c.B) > 1400
}

// on is the text for a surface whose colour a theme has chosen.
func on(c color.NRGBA) color.NRGBA {
	light, dark := rgb(0xffffff), rgb(0x000000)
	if themes.Contrast(themes.Color(light), themes.Color(c)) >= themes.Contrast(themes.Color(dark), themes.Color(c)) {
		return light
	}
	return dark
}

// hovered is a surface under the mouse. Light ones of a theme get darker.
func hovered(c color.NRGBA) color.NRGBA {
	if worn != nil && bright(c) {
		return shift(c, -0.1)
	}
	return shift(c, 0.1)
}

// opacity is that of a panel, which a theme with a picture decides.
func opacity(own uint8) uint8 {
	if worn != nil && worn.Background != nil {
		return uint8(worn.Opacity * 255)
	}
	return own
}

// hairline draws a thin border just inside r.
func hairline(gtx layout.Context, c color.NRGBA, r image.Rectangle) {
	stroke(gtx, c, r, radius(gtx, r.Size()))
}

func stroke(gtx layout.Context, c color.NRGBA, r image.Rectangle, round int) {
	w := max(gtx.Dp(1), 1)
	path := clip.Stroke{Path: clip.UniformRRect(r, round).Path(gtx.Ops), Width: float32(2 * w)}
	// Half of the stroke is outside, and cut off.
	defer clip.UniformRRect(r, round).Push(gtx.Ops).Pop()
	paint.FillShape(gtx.Ops, c, path.Op())
}

// bevel gives a shape a light edge at the top and left and a dark one at the
// bottom and right, as buttons in games have, or the other way round.
func bevel(gtx layout.Context, r image.Rectangle, round int, sunken bool) {
	w := max(gtx.Dp(2), 1)
	light, dark := color.NRGBA{R: 255, G: 255, B: 255, A: 0x50}, color.NRGBA{A: 0x70}
	if sunken {
		light, dark = dark, light
	}
	defer clip.UniformRRect(r, round).Push(gtx.Ops).Pop()
	fill(gtx, light, image.Rect(r.Min.X, r.Min.Y, r.Max.X-w, r.Min.Y+w))
	fill(gtx, light, image.Rect(r.Min.X, r.Min.Y+w, r.Min.X+w, r.Max.Y-w))
	fill(gtx, dark, image.Rect(r.Min.X, r.Max.Y-w, r.Max.X, r.Max.Y))
	fill(gtx, dark, image.Rect(r.Max.X-w, r.Min.Y, r.Max.X, r.Max.Y-w))
}

// plate is the surface of a button in the style of the theme.
func plate(gtx layout.Context, face color.NRGBA, r image.Rectangle, down, hover bool) {
	if buttonStyle == "outline" && face != gold && face != brick { // those two are filled
		if face.A > 0 {
			edge := alpha(white, 0xa0)
			if face == pebble { // fields, and what is switched off
				edge = alpha(mist, 0x80)
			}
			hairline(gtx, edge, r)
		}
		switch {
		case down:
			sheet(gtx, alpha(white, 0x38), r)
		case hover:
			sheet(gtx, alpha(white, 0x20), r)
		}
		return
	}
	if hover && face.A > 0 {
		face = hovered(face)
	}
	sheet(gtx, face, r) // also one that is clear, or edges elsewhere are smoothed a little differently
	if buttonStyle == "raised" && face.A > 0 {
		bevel(gtx, r, radius(gtx, r.Size()), down)
	}
}

// well is what options and typed text lie in.
func well(gtx layout.Context, r image.Rectangle) {
	sheet(gtx, pebble, r)
	switch buttonStyle {
	case "raised":
		bevel(gtx, r, radius(gtx, r.Size()), true)
	case "outline":
		hairline(gtx, alpha(mist, 0x80), r)
	}
}

// chosen marks the option that is selected.
func chosen(gtx layout.Context, r image.Rectangle) {
	if buttonStyle == "outline" {
		sheet(gtx, alpha(white, 0x20), r)
		hairline(gtx, gold, r)
		return
	}
	plate(gtx, stone, r, false, false)
}

// backing lies under a button on a picture, which an outline alone would not
// set apart from it.
func backing(gtx layout.Context, r image.Rectangle) {
	if buttonStyle == "outline" {
		sheet(gtx, ground, r)
	}
}

// tileBlock is the least side of the picture that a small tile is repeated into,
// so that a window is covered with a few of them.
const tileBlock = 512

// wallpaper draws the background picture of the theme, if it has one.
func (a *App) wallpaper(gtx layout.Context, size image.Point) bool {
	if a.look == nil || a.look.Background == nil {
		a.wall = nil
		return false
	}
	t, dir := *a.look, a.dir
	b := *t.Background
	p := a.local.get(fmt.Sprint("theme ", a.lookTurn), false, func() (image.Image, error) {
		data, err := themes.Picture(dir, t)
		if err != nil {
			return nil, err
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if !b.Tile {
			return shrink(img, image.Pt(fullSide, fullSide), false), nil
		}
		one := img.Bounds().Size()
		whole := image.NewRGBA(image.Rect(0, 0, one.X*((tileBlock+one.X-1)/one.X), one.Y*((tileBlock+one.Y-1)/one.Y)))
		for y := 0; y < whole.Rect.Dy(); y += one.Y {
			for x := 0; x < whole.Rect.Dx(); x += one.X {
				draw.Draw(whole, image.Rectangle{Min: image.Pt(x, y), Max: image.Pt(x, y).Add(one)}, img, img.Bounds().Min, draw.Src)
			}
		}
		return whole, nil
	})
	if p != nil {
		a.wall, a.wallOf = p, t.ID
	} else if a.wallOf == t.ID {
		p = a.wall // until the one that was read again is there
	}
	all := image.Rectangle{Max: size}
	fill(gtx, ground, all)
	switch {
	case p == nil:
	case b.Tile:
		img := p.img
		img.Filter = paint.FilterNearest
		// A whole number of pixels for each of the picture.
		k := b.Scale * max(int(gtx.Metric.PxPerDp+0.5), 1)
		one := img.Size()
		area := clip.Rect(all).Push(gtx.Ops)
		for y := 0; y < size.Y; y += one.Y * k {
			for x := 0; x < size.X; x += one.X * k {
				at := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(float32(k), float32(k))).Offset(f32.Pt(float32(x), float32(y)))).Push(gtx.Ops)
				edge := clip.Rect{Max: one}.Push(gtx.Ops)
				img.Add(gtx.Ops)
				paint.PaintOp{}.Add(gtx.Ops)
				edge.Pop()
				at.Pop()
			}
		}
		area.Pop()
	default:
		cover(gtx, p.img, size)
	}
	fill(gtx, alpha(ground, uint8(b.Dim*255)), all)
	return true
}

// dp is for sizes that a theme gives as plain numbers.
func dp(gtx layout.Context, v float32) int { return gtx.Dp(unit.Dp(v)) }

func fillRound(gtx layout.Context, c themes.Color, r image.Rectangle, round int) {
	paint.FillShape(gtx.Ops, color.NRGBA(c), clip.UniformRRect(r, round).Op(gtx.Ops))
}

func rgbaOf(c themes.Color, a uint8) color.NRGBA { return alpha(color.NRGBA(c), a) }
