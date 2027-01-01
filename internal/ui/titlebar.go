package ui

import (
	"image"
	"image/color"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// titleBar is for systems that leave it to the program, as GNOME does.
type titleBar struct {
	wanted            bool
	mode              app.WindowMode
	away, size, close clickable
	do                func(system.Action)
}

// window is everything in the window. Most systems put a title bar above it.
func (a *App) window(gtx layout.Context) {
	b := &a.title
	if !b.wanted {
		a.layout(gtx)
		return
	}
	all := image.Rectangle{Max: gtx.Constraints.Max}
	bar, rest := all, all
	bar.Max.Y = min(gtx.Dp(36), all.Max.Y-1)
	rest.Min.Y = bar.Max.Y
	within(gtx, rest, a.layout) // first, as it also chooses the colours
	gtx.Values = a.values
	within(gtx, bar, func(gtx layout.Context) layout.Dimensions { return b.layout(gtx, a.theme) })
}

func (b *titleBar) layout(gtx layout.Context, t *theme) layout.Dimensions {
	larger, ic, name := system.ActionMaximize, &iconLarger, lang.T("Maximize")
	if b.mode == app.Maximized {
		larger, ic, name = system.ActionUnmaximize, &iconSmaller, lang.T("Restore")
	}
	for c, do := range map[*clickable]system.Action{&b.away: system.ActionMinimize, &b.size: larger, &b.close: system.ActionClose} {
		if c.Clicked(gtx) {
			b.do(do)
		}
	}
	size := gtx.Constraints.Max
	paint.FillShape(gtx.Ops, hollow, clip.Rect{Max: size}.Op())
	layout.Center.Layout(gtx, t.strong(label, mist, "Tequila"))
	button := func(c *clickable, ic *icon, name string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := c.block(gtx, name, color.NRGBA{}, 10, 14, ic.layout(16, mist))
			t.hint(gtx, c, d.Size, name, layout.SE)
			return d
		})
	}
	layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		d := layout.Flex{}.Layout(gtx, button(&b.away, &iconMinus, lang.T("Minimize")), button(&b.size, ic, name), button(&b.close, &iconClose, lang.T("Close")))
		size.X -= d.Size.X
		return d
	})
	// This would take the clicks from the buttons too.
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
	return layout.Dimensions{Size: gtx.Constraints.Max}
}
