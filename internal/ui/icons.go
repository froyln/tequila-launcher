package ui

import (
	"image"
	"image/color"

	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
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
	iconGroup   = icon{icons.ActionLabel}
	iconTrash   = icon{icons.ActionDelete}
	iconDice    = icon{icons.PlacesCasino}
	iconGet     = icon{icons.FileFileDownload}
	iconSearch  = icon{icons.ActionSearch}
	iconPlus    = icon{icons.ContentAdd}
	iconMinus   = icon{icons.ContentRemove}
	iconCheck   = icon{icons.NavigationCheck}
	iconAll     = icon{icons.ActionDoneAll}
	iconClose   = icon{icons.NavigationClose}
	iconWorld   = icon{icons.SocialPublic}
	iconShare   = icon{icons.FileFileUpload}
	iconLarger  = icon{icons.ImageCropSquare}
	iconSmaller = icon{icons.ImageFilterNone}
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

// mark is the left half of the launcher's mark, an agave. The other half is the
// same in the shade: a is the light, and b the colour itself.
var mark = [15]string{
	".......b", ".......b", "..b...ab", "..a...ab", "..ab..ab", "...ab.ab", "b..aabab", "ab..abab",
	".ab.aabb", "..abaabb", "..aababb", "...aabab", "....aabb", ".....aab", "......bb",
}

// agave draws the launcher's mark in squares that lie on whole pixels, about as
// large as asked. packaging/icon.svg has the same one.
func agave(size unit.Dp, c color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		cell := max(1, (gtx.Dp(size)+8)/16)
		for _, tone := range []struct {
			cell  byte
			right bool
			color color.NRGBA
		}{{'a', false, shift(c, 0.45)}, {'b', false, c}, {'b', true, shift(c, -0.18)}, {'a', true, shift(c, -0.42)}} {
			paint.FillShape(gtx.Ops, tone.color, squares(squareKey{tone.cell, tone.right, cell}, func(put func(x, y int)) {
				for y, half := range mark {
					for x := range len(half) {
						switch {
						case half[x] != tone.cell:
						case tone.right:
							put(15-x, y)
						default:
							put(x, y)
						}
					}
				}
			}))
		}
		return layout.Dimensions{Size: image.Pt(16*cell, 15*cell)}
	}
}

type squareKey struct {
	what  byte
	right bool
	cell  int
}

var squareShapes = map[squareKey]clip.PathSpec{}

// squares is a shape made of squares, which draw puts. Like outlines, it is made
// only once.
func squares(key squareKey, draw func(put func(x, y int))) clip.Op {
	shape, ok := squareShapes[key]
	if !ok {
		var p clip.Path
		p.Begin(new(op.Ops))
		draw(func(x, y int) { square(&p, image.Pt(x, y).Mul(key.cell), key.cell) })
		shape = p.End()
		squareShapes[key] = shape
	}
	return clip.Outline{Path: shape}.Op()
}

func square(p *clip.Path, at image.Point, side int) {
	p.MoveTo(layout.FPt(at))
	p.LineTo(layout.FPt(at.Add(image.Pt(side, 0))))
	p.LineTo(layout.FPt(at.Add(image.Pt(side, side))))
	p.LineTo(layout.FPt(at.Add(image.Pt(0, side))))
	p.Close()
}

// pixelName is the product's name in a blocky type of our own, one letter at a
// time. The first seven rows are the height of the capital; the last two are for
// what hangs below the line.
var pixelName = [7][9]string{
	{"#####", "..#..", "..#..", "..#..", "..#..", "..#..", "..#.."},  // T
	{"", "", ".##.", "#..#", "####", "#...", ".###"},                 // e
	{"", "", ".###", "#..#", "#..#", "#..#", ".###", "...#", "...#"}, // q
	{"", "", "#..#", "#..#", "#..#", "#..#", ".###"},                 // u
	{"#", ".", "#", "#", "#", "#", "#"},                              // i
	{"#.", "#.", "#.", "#.", "#.", "#.", ".#"},                       // l
	{"", "", ".##.", "...#", ".###", "#..#", ".###"},                 // a
}

// wordmark draws the name in squares that lie on whole pixels, with a darker
// shadow as text in the game has. It takes the room of a capital, so that it is
// centred beside the mark; the tail of the q hangs below that.
func wordmark(c color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		cell := max(1, gtx.Dp(2))
		wide := -cell
		for _, letter := range pixelName {
			wide += (len(letter[6]) + 1) * cell
		}
		name := squares(squareKey{what: 'T', cell: cell}, func(put func(x, y int)) {
			x := 0
			for _, letter := range pixelName {
				for y, cells := range letter {
					for i, on := range cells {
						if on == '#' {
							put(x+i, y)
						}
					}
				}
				x += len(letter[6]) + 1
			}
		})
		shadow := color.NRGBA{R: c.R / 4, G: c.G / 4, B: c.B / 4, A: c.A}
		if !bright(c) { // dark text of a light theme has a light one
			shadow = shift(c, 0.75)
		}
		off := op.Offset(image.Pt(cell, cell)).Push(gtx.Ops)
		paint.FillShape(gtx.Ops, shadow, name)
		off.Pop()
		paint.FillShape(gtx.Ops, c, name)
		size := image.Pt(wide+cell, 7*cell)
		defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
		semantic.LabelOp("Tequila").Add(gtx.Ops)
		return layout.Dimensions{Size: size}
	}
}
