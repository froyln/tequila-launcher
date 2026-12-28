package ui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
)

// clickable is a widget.Clickable that shows a focus ring for keyboard users
// only. Clicking with the mouse also moves the focus, but needs no ring.
type clickable struct {
	widget.Clickable
	byPointer bool
}

func (c *clickable) layout(gtx layout.Context, name string, w layout.Widget) layout.Dimensions {
	focused := gtx.Focused(&c.Clickable)
	c.byPointer = focused && (c.byPointer || c.Pressed())
	return c.Clickable.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.LabelOp(name).Add(gtx.Ops)
		d := w(gtx)
		if gtx.Enabled() {
			defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
			pointer.CursorPointer.Add(gtx.Ops)
		}
		if focused && !c.byPointer {
			frame(gtx, white, image.Rectangle{Max: d.Size}, gtx.Dp(px))
		}
		return d
	})
}

// block draws a bevelled button around w. It sinks while pressed.
func (c *clickable) block(gtx layout.Context, name string, face color.NRGBA, v, h unit.Dp, w layout.Widget) layout.Dimensions {
	pressed := c.Pressed()
	if c.Hovered() && !pressed {
		face = shift(face, 0.14)
	}
	return c.layout(gtx, name, func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			bevel(gtx, face, gtx.Constraints.Min, pressed)
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}, func(gtx layout.Context) layout.Dimensions {
			// The lower edge is thicker, so the content sits slightly high.
			in := layout.Inset{Top: v, Bottom: v + px, Left: h, Right: h}
			if pressed {
				in.Top, in.Bottom = in.Top+px, in.Bottom-px
			}
			return in.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Center.Layout(gtx, w)
			})
		})
	})
}

func (t *theme) button(gtx layout.Context, c *clickable, face color.NRGBA, ic *icon, name string) layout.Dimensions {
	fg := white
	if face == gold {
		fg = umber
	}
	if !gtx.Enabled() {
		face, fg = pebble, alpha(mist, 0x70)
	}
	return c.block(gtx, name, face, 8, 16, func(gtx layout.Context) layout.Dimensions {
		if ic == nil {
			return t.pixel(label, fg, name)(gtx)
		}
		return row(gtx, layout.Rigid(ic.layout(12, fg)), gap(10), layout.Rigid(t.pixel(label, fg, name)))
	})
}

func (t *theme) iconButton(gtx layout.Context, c *clickable, ic *icon, name string) layout.Dimensions {
	fg := white
	if !gtx.Enabled() {
		fg = alpha(mist, 0x50)
	}
	return c.block(gtx, name, stone, 11, 12, ic.layout(12, fg))
}

// bigIconButton is as tall as bigButton.
func (t *theme) bigIconButton(gtx layout.Context, c *clickable, ic *icon, name string) layout.Dimensions {
	return c.block(gtx, name, stone, 17, 17, ic.layout(24, white))
}

// tooltip draws a name above the current position, centred on x but kept
// between left and right.
func (t *theme) tooltip(gtx layout.Context, name string, x, left, right int) {
	m := op.Record(gtx.Ops)
	gtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(320), gtx.Dp(60))}
	d := pad(6, 12, t.pixel(label, white, name))(gtx)
	call := m.Stop()
	at := min(max(x-d.Size.X/2, left), max(right-d.Size.X, left))
	// Deferred, so that it is drawn over whatever comes later.
	m = op.Record(gtx.Ops)
	off := op.Offset(image.Pt(at, -d.Size.Y-gtx.Dp(12))).Push(gtx.Ops)
	bevel(gtx, obsidian, d.Size, false)
	call.Add(gtx.Ops)
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

// choice is a row of options of which exactly one is selected.
type choice struct {
	index  int
	clicks []clickable
}

// update handles clicks and reports whether the selection changed.
func (c *choice) update(gtx layout.Context, n int) bool {
	if len(c.clicks) != n {
		c.clicks = make([]clickable, n)
	}
	old := c.index
	for i := range c.clicks {
		if c.clicks[i].Clicked(gtx) {
			c.index = i
		}
	}
	return c.index != old
}

func (c *choice) layout(gtx layout.Context, t *theme, names ...string) layout.Dimensions {
	children := make([]layout.FlexChild, len(names))
	for i, name := range names {
		children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			face, fg := pebble, mist
			if i == c.index {
				face, fg = gold, umber
			}
			return c.clicks[i].block(gtx, name, face, 7, 12, func(gtx layout.Context) layout.Dimensions {
				semantic.SelectedOp(i == c.index).Add(gtx.Ops)
				return t.pixel(label, fg, name)(gtx)
			})
		})
	}
	return layout.Flex{Gap: -gtx.Dp(px)}.Layout(gtx, children...) // neighbours share an outline
}

func (t *theme) checkbox(gtx layout.Context, c *clickable, on bool, name string) layout.Dimensions {
	return c.layout(gtx, name, func(gtx layout.Context) layout.Dimensions {
		semantic.SelectedOp(on).Add(gtx.Ops)
		return pad(4, 4, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := image.Pt(gtx.Dp(22), gtx.Dp(22))
				if on {
					bevel(gtx, gold, size, false)
					defer op.Offset(image.Pt(gtx.Dp(5), gtx.Dp(4))).Push(gtx.Ops).Pop()
					iconCheck.layout(12, umber)(gtx)
				} else {
					sunken(gtx, size, c.Hovered())
				}
				return layout.Dimensions{Size: size}
			}), gap(8), layout.Rigid(t.text(body, regular, white, name)))
		})(gtx)
	})
}

// sunken draws the hollow used for slots and text fields.
func sunken(gtx layout.Context, size image.Point, lit bool) {
	w := gtx.Dp(px)
	edge := pebble
	if lit {
		edge = stone
	}
	fill(gtx, hollow, image.Rectangle{Max: size})
	frame(gtx, edge, image.Rectangle{Max: size}, w)
}

// input draws a single-line text field with a hint shown while it is empty.
func (t *theme) input(gtx layout.Context, e *widget.Editor, ic *icon, hint string) layout.Dimensions {
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		size := gtx.Constraints.Min
		sunken(gtx, size, false)
		if gtx.Focused(e) {
			frame(gtx, gold, image.Rectangle{Max: size}, gtx.Dp(px))
		}
		return layout.Dimensions{Size: size}
	}, pad(10, 12, func(gtx layout.Context) layout.Dimensions {
		field := layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			semantic.LabelOp(hint).Add(gtx.Ops)
			return layout.Stack{}.Layout(gtx,
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					if e.Len() > 0 {
						return layout.Dimensions{}
					}
					return t.text(body, regular, alpha(mist, 0xb0), hint)(gtx)
				}),
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					e.LineHeightScale = 1.3
					return e.Layout(gtx, t.shaper, font.Font{Typeface: "Barlow"}, body, brush(gtx, white), brush(gtx, stone))
				}),
			)
		})
		if ic == nil {
			return row(gtx, field)
		}
		return row(gtx, layout.Rigid(ic.layout(12, mist)), gap(10), field)
	}))
}

// changed drains the editor's events and reports whether its text changed.
func changed(gtx layout.Context, e *widget.Editor) bool {
	any := false
	for {
		ev, ok := e.Update(gtx)
		if !ok {
			return any
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			any = true
		}
	}
}

// pressed returns the first of the named keys pressed since the last frame,
// or an empty name.
func pressed(gtx layout.Context, names ...key.Name) key.Name {
	var hit key.Name
	for _, n := range names {
		for {
			ev, ok := gtx.Event(key.Filter{Name: n})
			if !ok {
				break
			}
			if e, ok := ev.(key.Event); ok && e.State == key.Press && hit == "" {
				hit = n
			}
		}
	}
	return hit
}

var digits = []key.Name{"1", "2", "3", "4", "5", "6", "7", "8", "9"}

// message fills a view that has nothing to list: loading, empty or failed.
func (t *theme) message(gtx layout.Context, head, detail string, action layout.Widget) layout.Dimensions {
	return layout.Center.Layout(gtx, width(380, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(t.pixels(0, heading, white, head)),
			gap(6),
			layout.Rigid(t.lines(0, body, regular, mist, detail)),
			gap(16),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if action == nil {
					return layout.Dimensions{}
				}
				gtx.Constraints.Min.X = 0
				return action(gtx)
			}),
		)
	}))
}
