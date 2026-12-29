package ui

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// icon is a line drawing. The zero icon is empty.
type icon struct{ data []byte }

var (
	iconPlay    = icon{icons.AVPlayArrow}
	iconStop    = icon{icons.AVStop}
	iconLines   = icon{icons.ActionSubject}
	iconPlayer  = icon{icons.SocialPerson}
	iconPicture = icon{icons.ImageImage}
	iconGear    = icon{icons.ActionSettings}
	iconBack    = icon{icons.NavigationChevronLeft}
	iconNext    = icon{icons.NavigationChevronRight}
	iconPencil  = icon{icons.ContentCreate}
	iconCopy    = icon{icons.ContentContentCopy}
	iconOpen    = icon{icons.NavigationExpandMore}
	iconClosed  = icon{icons.NavigationChevronRight}
	iconCube    = icon{icons.ActionDashboard}
	iconFolder  = icon{icons.FileFolderOpen}
	iconTrash   = icon{icons.ActionDelete}
	iconDice    = icon{icons.PlacesCasino}
	iconGet     = icon{icons.FileFileDownload}
	iconSearch  = icon{icons.ActionSearch}
	iconPlus    = icon{icons.ContentAdd}
	iconMinus   = icon{icons.ContentRemove}
	iconCheck   = icon{icons.NavigationCheck}
	iconClose   = icon{icons.NavigationClose}
	iconWorld   = icon{icons.SocialPublic}
	iconShare   = icon{icons.FileFileUpload}
)

// widget.Icon remembers only the last size and colour it was drawn in, so each
// combination has its own.
type iconKey struct {
	icon  *icon
	size  int
	color color.NRGBA
}

var drawnIcons = map[iconKey]*widget.Icon{}

func (ic *icon) layout(size unit.Dp, c color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		side := gtx.Dp(size)
		gtx.Constraints = layout.Exact(image.Pt(side, side))
		if ic.data != nil {
			key := iconKey{ic, side, c}
			w := drawnIcons[key]
			if w == nil {
				w, _ = widget.NewIcon(ic.data) // built in, so it is always valid
				drawnIcons[key] = w
			}
			w.Layout(gtx, c)
		}
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
}

// agave is the launcher's mark: five leaves.
func agave(size unit.Dp, c color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		side := float32(gtx.Dp(size))
		at := func(x, y float32) f32.Point { return f32.Pt(x*side, y*side) }
		var p clip.Path
		p.Begin(gtx.Ops)
		for _, leaf := range [][2]f32.Point{ // tip, and how far its middle bends outwards
			{at(0.5, 0.06), at(0.13, 0)}, {at(0.2, 0.2), at(0.09, -0.09)}, {at(0.8, 0.2), at(0.09, 0.09)},
			{at(0.03, 0.52), at(0.03, -0.12)}, {at(0.97, 0.52), at(0.03, 0.12)},
		} {
			base, tip, bend := at(0.5, 0.92), leaf[0], leaf[1]
			mid := base.Add(tip).Mul(0.5)
			p.MoveTo(base)
			p.QuadTo(mid.Sub(bend), tip)
			p.QuadTo(mid.Add(bend), base)
			p.Close()
		}
		paint.FillShape(gtx.Ops, c, clip.Outline{Path: p.End()}.Op())
		return layout.Dimensions{Size: image.Pt(int(side), int(side))}
	}
}
