package ui

import (
	"image"

	"gioui.org/io/event"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"
)

// minimal reports whether the user prefers the minimal design. It has the same
// colours, buttons and motion as the other one, but instances are small icons
// and the background is plain. Large worlds are not even painted.
func (a *App) minimal() bool { return a.settings.Design != "worlds" }

// small returns the picture of a world for the panel, or for what else is some
// pixels wide. Up to the size of the quick one there is no need to paint another.
func (a *App) small(w world, keep bool, wide int) *picture {
	quick := a.thumb(w, keep)
	if wide <= 320 {
		return quick
	}
	if p := a.paint(w, image.Pt(800, 450), 3, keep); p != nil {
		return p
	}
	return quick
}

func (a *App) iconSize() unit.Dp {
	switch a.settings.Tiles {
	case "tiny":
		return 36
	case "small":
		return 52
	case "large":
		return 104
	case "huge":
		return 140
	}
	return 76
}

// iconTile draws an instance as a small picture with its name below.
func (l *library) iconTile(gtx layout.Context, a *App, it *instanceItem) layout.Dimensions {
	chosen, w := it.ID == l.selected, gtx.Constraints.Max.X
	return it.click.layout(gtx, it.Name, func(gtx layout.Context) layout.Dimensions {
		semantic.SelectedOp(chosen).Add(gtx.Ops)
		d := pad(8, 4, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					side := gtx.Dp(a.iconSize())
					a.instancePicture(gtx, it, image.Pt(side, side), chosen)
					a.corner(gtx, it, image.Pt(side, side), chosen)
					return layout.Dimensions{Size: image.Pt(side, side)}
				}),
				gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = 0
					fg := mist
					if chosen || it.click.Hovered() {
						fg = white
					}
					return a.theme.strongs(text.Middle, 2, 14, fg, it.Name)(gtx)
				}))
		})(gtx)
		box := image.Rect(0, 0, w, d.Size.Y)
		defer clip.Rect(box).Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, &it.right)
		return layout.Dimensions{Size: box.Max}
	})
}
