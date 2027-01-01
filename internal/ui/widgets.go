package ui

import (
	"image"
	"image/color"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// clickable is a widget.Clickable that shows a focus ring for keyboard users
// only. Clicking with the mouse also moves the focus, but needs no ring.
type clickable struct {
	widget.Clickable
	byPointer bool
	live      bool      // it was shown since the last look for clicks
	sink      glide     // 100 while pressed, then back to 0
	over      time.Time // since when the mouse is on it, for its hint
	hushed    bool      // it was pressed, so the hint is not needed
	calm      bool      // something else answers a click, such as a border
}

// Clicked reports whether there was a click. Lists can be much longer than what
// is on screen, so it costs nothing for what cannot have been clicked.
func (c *clickable) Clicked(gtx layout.Context) bool {
	if !c.live {
		return false
	}
	if c.Clickable.Clicked(gtx) {
		return true
	}
	c.live = c.Hovered() || c.Pressed() // until it knows that the mouse has left
	return false
}

func (c *clickable) layout(gtx layout.Context, name string, w layout.Widget) layout.Dimensions {
	c.live = true
	focused := gtx.Focused(&c.Clickable)
	c.byPointer = focused && (c.byPointer || c.Pressed())
	return c.Clickable.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.LabelOp(name).Add(gtx.Ops)
		m := op.Record(gtx.Ops)
		d := w(gtx)
		call := m.Stop()
		if c.Pressed() && !c.calm {
			c.sink.from(100)
		}
		// The same few pixels for a small button and a large card.
		small := min(float32(gtx.Dp(7))/float32(max(d.Size.X, 1)), 0.08)
		scaled(gtx, d.Size, 1-small*c.sink.to(gtx, 0, 13)/100, call)
		if !c.calm {
			ripple(gtx, d.Size, c.History())
		}
		if gtx.Enabled() {
			defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
			pointer.CursorPointer.Add(gtx.Ops)
		}
		if focused && !c.byPointer {
			frame(gtx, white, image.Rectangle{Max: d.Size})
		}
		return d
	})
}

// block draws a button around w.
func (c *clickable) block(gtx layout.Context, name string, face color.NRGBA, v, h unit.Dp, w layout.Widget) layout.Dimensions {
	hover := c.Hovered() && !c.Pressed()
	return c.layout(gtx, name, func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			plate(gtx, face, image.Rectangle{Max: gtx.Constraints.Min}, c.Pressed(), hover)
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}, pad(v, h, func(gtx layout.Context) layout.Dimensions { return layout.Center.Layout(gtx, w) }))
	})
}

func (t *theme) button(gtx layout.Context, c *clickable, face color.NRGBA, ic *icon, name string) layout.Dimensions {
	fg := white
	switch face {
	case gold:
		fg = umber
	case brick:
		fg = on(brick)
	}
	if !gtx.Enabled() && !t.covered {
		face, fg = pebble, alpha(mist, 0xc0)
	}
	return c.block(gtx, name, face, 8, 16, func(gtx layout.Context) layout.Dimensions {
		if ic == nil {
			return t.strong(label, fg, name)(gtx)
		}
		return row(gtx, layout.Rigid(ic.layout(18, fg)), gap(8), layout.Rigid(t.strong(label, fg, name)))
	})
}

// iconButton has no words, so its name shows once the mouse rests on it.
func (t *theme) iconButton(gtx layout.Context, c *clickable, ic *icon, name string) layout.Dimensions {
	return t.iconButtonAt(gtx, c, ic, name, layout.NE)
}

// iconButtonAt is iconButton with a choice of where its name goes: above (N) or
// below (S), from its left edge (W) or up to its right one (E).
func (t *theme) iconButtonAt(gtx layout.Context, c *clickable, ic *icon, name string, to layout.Direction) layout.Dimensions {
	fg := white
	if !gtx.Enabled() && !t.covered {
		fg = alpha(mist, 0x50)
	}
	d := c.block(gtx, name, stone, 9, 9, ic.layout(18, fg))
	t.hint(gtx, c, d.Size, name, to)
	return d
}

const hintAfter = 450 * time.Millisecond

// hint names a button beside it, above everything else. It waits a moment, so
// that nothing flickers on the way to somewhere else.
func (t *theme) hint(gtx layout.Context, c *clickable, button image.Point, name string, to layout.Direction) {
	switch {
	case !gtx.Enabled() || !c.Hovered():
		c.over, c.hushed = time.Time{}, false
		return
	case c.Pressed():
		c.hushed = true
	case c.over.IsZero():
		c.over = gtx.Now
	}
	if c.hushed {
		return
	}
	if at := c.over.Add(hintAfter); gtx.Now.Before(at) {
		gtx.Execute(op.InvalidateCmd{At: at})
		return
	}
	gtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(300), gtx.Dp(60))}
	m := op.Record(gtx.Ops)
	d := pad(4, 9, t.text(small, medium, hollow, name))(gtx)
	words := m.Stop()
	at := image.Pt(0, -d.Size.Y-gtx.Dp(4))
	if to == layout.SE || to == layout.SW {
		at.Y = button.Y + gtx.Dp(4)
	}
	if to == layout.NE || to == layout.SE {
		at.X = button.X - d.Size.X
	}
	m = op.Record(gtx.Ops)
	off := op.Offset(at).Push(gtx.Ops)
	sheet(gtx, white, image.Rectangle{Max: d.Size})
	words.Add(gtx.Ops)
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

// beside puts a control right of a text. Where less than room would be left
// for the text, the control goes below it instead. It is laid out only once, as
// its buttons must be.
func beside(gtx layout.Context, room unit.Dp, text, control layout.Widget) layout.Dimensions {
	space := gtx.Dp(24)
	m := op.Record(gtx.Ops)
	c := gtx
	c.Constraints.Min = image.Point{}
	c.Constraints.Max.X = max(gtx.Constraints.Max.X-space, 0)
	d := control(c)
	call := m.Stop()
	put := func(gtx layout.Context) layout.Dimensions {
		call.Add(gtx.Ops)
		return d
	}
	if c.Constraints.Max.X-d.Size.X < gtx.Dp(room) {
		return column(gtx, layout.Rigid(text), gap(8), layout.Rigid(put))
	}
	return row(gtx, layout.Flexed(1, text), gap(24), layout.Rigid(put))
}

// choice is a row of options of which exactly one is selected.
type choice struct {
	index  int
	clicks []clickable
	dots   []color.NRGBA // colours to show before the names, if any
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
	tight := gtx.Constraints.Max.X < gtx.Dp(700)
	if len(c.clicks) != len(names) {
		// A setting that has only just appeared was not updated yet.
		c.clicks = make([]clickable, len(names))
	}
	calls := make([]op.CallOp, len(names))
	spots := make([]image.Rectangle, len(names))
	var at, size image.Point
	var tall int // of the row being filled
	for i, name := range names {
		each := func(gtx layout.Context) layout.Dimensions {
			fg := mist
			if i == c.index || c.clicks[i].Hovered() {
				fg = white
			}
			return c.clicks[i].block(gtx, name, color.NRGBA{}, 7, 12, func(gtx layout.Context) layout.Dimensions {
				semantic.SelectedOp(i == c.index).Add(gtx.Ops)
				if c.dots == nil {
					return t.strong(label, fg, name)(gtx)
				}
				dot := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					size := image.Pt(gtx.Dp(12), gtx.Dp(12))
					paint.FillShape(gtx.Ops, c.dots[i], clip.Ellipse{Max: size}.Op(gtx.Ops))
					return layout.Dimensions{Size: size}
				})
				if tight && i != c.index {
					return row(gtx, dot, layout.Rigid(t.strong(label, fg, ""))) // as tall as the others
				}
				return row(gtx, dot, gap(7), layout.Rigid(t.strong(label, fg, name)))
			})
		}
		m := op.Record(gtx.Ops)
		one := gtx
		one.Constraints.Min = image.Point{}
		d := each(one)
		calls[i] = m.Stop()
		if at.X > 0 && at.X+d.Size.X > gtx.Constraints.Max.X { // the names break into more rows
			at = image.Pt(0, at.Y+tall)
			tall = 0
		}
		spots[i] = image.Rectangle{Min: at, Max: at.Add(d.Size)}
		at.X, tall = at.X+d.Size.X, max(tall, d.Size.Y)
		size = image.Pt(max(size.X, at.X), at.Y+tall)
	}
	well(gtx, image.Rectangle{Max: size})
	if c.index >= 0 && c.index < len(spots) {
		chosen(gtx, spots[c.index])
	}
	for i, call := range calls {
		off := op.Offset(spots[i].Min).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
	}
	return layout.Dimensions{Size: size}
}

// column shows the names below each other, like the navigation at a side.
func (c *choice) column(gtx layout.Context, t *theme, names ...string) layout.Dimensions {
	children := make([]layout.FlexChild, len(names))
	for i, name := range names {
		children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return c.clicks[i].layout(gtx, name, func(gtx layout.Context) layout.Dimensions {
				semantic.SelectedOp(i == c.index).Add(gtx.Ops)
				return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					r := image.Rectangle{Max: gtx.Constraints.Min}
					if i == c.index {
						chosen(gtx, r)
					} else if c.clicks[i].Hovered() {
						sheet(gtx, alpha(white, 0x12), r)
					}
					return layout.Dimensions{Size: gtx.Constraints.Min}
				}, pad(9, 14, func(gtx layout.Context) layout.Dimensions { return t.strong(label, white, name)(gtx) }))
			})
		})
	}
	return column(gtx, children...)
}

// tick is a checkbox whose name is written elsewhere.
func (t *theme) tick(gtx layout.Context, c *clickable, on bool, name string) layout.Dimensions {
	return t.box(gtx, c, on, name, "")
}

func (t *theme) checkbox(gtx layout.Context, c *clickable, on bool, name string) layout.Dimensions {
	return t.box(gtx, c, on, name, name)
}

func (t *theme) box(gtx layout.Context, c *clickable, on bool, name, shown string) layout.Dimensions {
	return c.layout(gtx, name, func(gtx layout.Context) layout.Dimensions {
		semantic.SelectedOp(on).Add(gtx.Ops)
		return pad(4, 4, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := image.Pt(gtx.Dp(20), gtx.Dp(20))
				face := pebble
				if on {
					face = gold
				} else if c.Hovered() {
					face = stone
				}
				round := min(cornerControls*5/8, 6)
				box := clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(unit.Dp(round)))
				paint.FillShape(gtx.Ops, face, outline(box))
				if !on { // an empty one needs an edge to be seen
					in := clip.UniformRRect(image.Rectangle{Max: size}.Inset(1), gtx.Dp(unit.Dp(max(round-1, 0))))
					paint.FillShape(gtx.Ops, alpha(mist, 0x60), border(in, gtx.Dp(1)))
				}
				if on {
					defer op.Offset(image.Pt(gtx.Dp(1), gtx.Dp(1))).Push(gtx.Ops).Pop()
					iconCheck.layout(18, umber)(gtx)
				}
				return layout.Dimensions{Size: size}
			}), gap(8), layout.Rigid(t.text(body, regular, white, shown)))
		})(gtx)
	})
}

// input draws a single-line text field with a hint shown while it is empty.
func (t *theme) input(gtx layout.Context, e *widget.Editor, ic *icon, hint string) layout.Dimensions {
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		size := gtx.Constraints.Min
		well(gtx, image.Rectangle{Max: size})
		if gtx.Focused(e) {
			frame(gtx, gold, image.Rectangle{Max: size})
		}
		return layout.Dimensions{Size: size}
	}, pad(10, 12, func(gtx layout.Context) layout.Dimensions {
		field := layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			d := layout.Stack{}.Layout(gtx,
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					if e.Len() > 0 {
						return layout.Dimensions{}
					}
					return t.text(body, regular, alpha(mist, 0xb0), hint)(gtx)
				}),
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					e.LineHeightScale = 1.3
					t.need(e.Text())
					return e.Layout(gtx, t.shaper, t.face(regular), body, brush(gtx, white), brush(gtx, stone))
				}),
			)
			call := m.Stop()
			defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
			semantic.LabelOp(hint).Add(gtx.Ops)
			call.Add(gtx.Ops)
			return d
		})
		if ic == nil {
			return row(gtx, field)
		}
		return row(gtx, layout.Rigid(ic.layout(18, mist)), gap(10), field)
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

// chord reports whether a letter was pressed together with Ctrl, or Command
// on macOS.
func chord(gtx layout.Context, letter key.Name) bool {
	hit := false
	for {
		ev, ok := gtx.Event(key.Filter{Required: key.ModShortcut, Name: letter})
		if !ok {
			return hit
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			hit = true
		}
	}
}

// stepper changes an amount of memory.
type stepper struct{ less, more clickable }

const memoryStep = 512

func (s *stepper) update(gtx layout.Context, mb int) int {
	if s.less.Clicked(gtx) {
		mb = max(mb-memoryStep, core.MinMemory)
	}
	if s.more.Clicked(gtx) {
		mb = max(min(mb+memoryStep, core.MemoryLimit()), mb)
	}
	return mb
}

func (s *stepper) layout(gtx layout.Context, t *theme, mb int) layout.Dimensions {
	step := func(c *clickable, ic *icon, name string, on bool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !on {
				gtx = gtx.Disabled()
			}
			return t.iconButton(gtx, c, ic, name)
		})
	}
	return row(gtx,
		step(&s.less, &iconMinus, lang.T("Less memory"), mb > core.MinMemory),
		layout.Rigid(width(84, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, t.strong(17, white, memory(mb)))
		})),
		step(&s.more, &iconPlus, lang.T("More memory"), mb < core.MemoryLimit()))
}

// flat is a quiet card behind something.
func flat(gtx layout.Context, face color.NRGBA) layout.Dimensions {
	sheet(gtx, face, image.Rectangle{Max: gtx.Constraints.Min})
	return layout.Dimensions{Size: gtx.Constraints.Min}
}

// message fills a view that has nothing to list: loading, empty or failed.
func (t *theme) message(gtx layout.Context, head, detail string, action layout.Widget) layout.Dimensions {
	return layout.Center.Layout(gtx, width(380, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(t.strongs(text.Start, 0, heading, white, head)),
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

// grid lays out n equal cells at least as wide as given, scrolling downwards.
func (t *theme) grid(gtx layout.Context, l *widget.List, n int, least unit.Dp, cell func(gtx layout.Context, i int) layout.Dimensions) layout.Dimensions {
	space := gtx.Dp(12)
	cols := max((gtx.Constraints.Max.X+space)/(gtx.Dp(least)+space), 1)
	return t.list(gtx, l, (n+cols-1)/cols, func(gtx layout.Context, r int) layout.Dimensions {
		w := (gtx.Constraints.Max.X - space*cols) / cols // leaves room before the scrollbar
		children := make([]layout.FlexChild, 0, cols)
		for i := r * cols; i < min((r+1)*cols, n); i++ {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
				return cell(gtx, i)
			}))
		}
		return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Gap: space}.Layout(gtx, children...)
		})
	})
}
