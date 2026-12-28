package ui

import (
	"image/color"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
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

func (c *clickable) layout(gtx layout.Context, label string, r unit.Dp, w layout.Widget) layout.Dimensions {
	focused := gtx.Focused(&c.Clickable)
	c.byPointer = focused && (c.byPointer || c.Pressed())
	return c.Clickable.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.LabelOp(label).Add(gtx.Ops)
		d := w(gtx)
		if gtx.Enabled() {
			defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
			pointer.CursorPointer.Add(gtx.Ops)
		}
		if focused && !c.byPointer {
			outline(gtx, reposado, d.Size, r, 2)
		}
		return d
	})
}

type buttonKind int

const (
	plain   buttonKind = iota
	primary            // the one main action of a view
	danger
)

func (t *theme) button(gtx layout.Context, c *clickable, k buttonKind, ic *icon, label string) layout.Dimensions {
	bg, fg, weight := leaf, salt, medium
	if c.Hovered() {
		bg = stem
	}
	switch k {
	case primary:
		bg, fg, weight = reposado, ink, semibold
		if c.Hovered() {
			bg = amber
		}
	case danger:
		fg = clay
	}
	if !gtx.Enabled() {
		bg, fg = field, stem
	}
	return c.layout(gtx, label, radius, func(gtx layout.Context) layout.Dimensions {
		return surface(gtx, bg, radius, pad(8, 14, func(gtx layout.Context) layout.Dimensions {
			// Centred for buttons that are stretched to a given width.
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if ic == nil {
					return t.text(body, weight, fg, label)(gtx)
				}
				return row(gtx, layout.Rigid(ic.layout(12, fg)), gap(8), layout.Rigid(t.text(body, weight, fg, label)))
			})
		}))
	})
}

func (t *theme) iconButton(gtx layout.Context, c *clickable, ic *icon, label string, active bool) layout.Dimensions {
	bg, fg := color.NRGBA{}, ash
	if active {
		bg, fg = leaf, salt
	} else if c.Hovered() {
		bg, fg = field, salt
	}
	if !gtx.Enabled() {
		fg = stem
	}
	return c.layout(gtx, label, radius, func(gtx layout.Context) layout.Dimensions {
		return surface(gtx, bg, radius, pad(10, 10, ic.layout(12, fg)))
	})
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

func (c *choice) layout(gtx layout.Context, t *theme, labels ...string) layout.Dimensions {
	return surface(gtx, field, radius, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, len(labels))
		for i, label := range labels {
			children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				k := &c.clicks[i]
				bg, fg := color.NRGBA{}, ash
				if i == c.index {
					bg, fg = stem, salt
				} else if k.Hovered() {
					fg = salt
				}
				return k.layout(gtx, label, radius, func(gtx layout.Context) layout.Dimensions {
					semantic.SelectedOp(i == c.index).Add(gtx.Ops)
					return surface(gtx, bg, radius, pad(8, 14, t.text(body, medium, fg, label)))
				})
			})
		}
		return row(gtx, children...)
	})
}

func (t *theme) checkbox(gtx layout.Context, c *clickable, on bool, label string) layout.Dimensions {
	return c.layout(gtx, label, radius, func(gtx layout.Context) layout.Dimensions {
		semantic.SelectedOp(on).Add(gtx.Ops)
		return pad(6, 4, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				bg, fg := leaf, color.NRGBA{}
				if on {
					bg, fg = reposado, ink
				} else if c.Hovered() {
					bg = stem
				}
				return surface(gtx, bg, 2, pad(3, 3, iconCheck.layout(12, fg)))
			}), gap(10), layout.Rigid(t.text(body, regular, salt, label)))
		})(gtx)
	})
}

// input draws a single-line text field with a hint shown while it is empty.
func (t *theme) input(gtx layout.Context, e *widget.Editor, ic *icon, hint string) layout.Dimensions {
	d := surface(gtx, leaf, radius, pad(9, 12, func(gtx layout.Context) layout.Dimensions {
		text := layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			semantic.LabelOp(hint).Add(gtx.Ops)
			f := font.Font{Typeface: "Barlow"}
			return layout.Stack{}.Layout(gtx,
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					if e.Len() > 0 {
						return layout.Dimensions{}
					}
					return t.text(body, regular, ash, hint)(gtx)
				}),
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					e.LineHeightScale = 1.3
					return e.Layout(gtx, t.shaper, f, body, brush(gtx, salt), brush(gtx, stem))
				}),
			)
		})
		if ic == nil {
			return row(gtx, text)
		}
		return row(gtx, layout.Rigid(ic.layout(12, ash)), gap(10), text)
	}))
	if gtx.Focused(e) {
		outline(gtx, reposado, d.Size, radius, 2)
	}
	return d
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

// escape reports whether the Escape key was pressed.
func escape(gtx layout.Context) bool {
	hit := false
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			return hit
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			hit = true
		}
	}
}

// message fills a view that has nothing to list: loading, empty or failed.
func (t *theme) message(gtx layout.Context, head, detail string, action layout.Widget) layout.Dimensions {
	return layout.Center.Layout(gtx, width(380, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(t.lines(0, heading, semibold, salt, head)),
			gap(6),
			layout.Rigid(t.lines(0, body, regular, ash, detail)),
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
