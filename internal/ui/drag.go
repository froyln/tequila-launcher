package ui

import (
	"image"
	"slices"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// carried is an instance or a group that the mouse is moving.
type carried struct {
	it       *instanceItem // or nil for a group
	group    string
	from, at f32.Point
	on       bool // it has moved far enough to be no click
}

// spot is a place where something can be dropped.
type spot struct {
	ok     bool
	group  string
	placed bool            // between instances, and not just into the group
	before string          // the instance that comes after it, if any
	mark   image.Rectangle // the line that shows the place
}

// pointed follows the mouse in and around the grid: a click on nothing, a
// right-click on a heading or on nothing, and dragging.
func (l *library) pointed(gtx layout.Context, a *App) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &l.empty, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			return
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Press:
			l.drag = carried{}
			it, group, heading := l.under()
			switch {
			case e.Buttons == pointer.ButtonPrimary && it != nil:
				l.drag = carried{it: it, from: e.Position}
			case e.Buttons == pointer.ButtonPrimary && heading:
				l.drag = carried{group: group, from: e.Position}
			case e.Buttons == pointer.ButtonPrimary:
				l.selected = ""
				gtx.Execute(op.InvalidateCmd{})
			case e.Buttons == pointer.ButtonSecondary && it == nil: // an instance has its own menu
				l.spaceMenu(a, group)
			}
			if e.Source != pointer.Mouse { // a finger scrolls
				l.drag = carried{}
			}
		case pointer.Drag:
			d := &l.drag
			if d.it == nil && d.group == "" {
				continue
			}
			d.at = e.Position
			if far := d.at.Sub(d.from); !d.on && max(far.X, -far.X, far.Y, -far.Y) > float32(gtx.Dp(6)) {
				d.on = true
				gtx.Execute(pointer.GrabCmd{Tag: &l.empty, ID: e.PointerID}) // so that it is no click
			}
			gtx.Execute(op.InvalidateCmd{})
		case pointer.Release:
			d := l.drag
			l.drag = carried{}
			if d.on {
				l.drop(a, d, l.target(e.Position))
				gtx.Execute(op.InvalidateCmd{})
			}
		case pointer.Cancel:
			l.drag = carried{}
		}
	}
}

// under returns the instance or the heading that the mouse is on. What is no
// longer on screen never heard that the mouse has left, so it is not asked.
func (l *library) under() (it *instanceItem, group string, heading bool) {
	first := min(l.list.Position.First, len(l.lines))
	for _, ln := range l.lines[first:min(first+l.list.Position.Count, len(l.lines))] {
		for _, it := range ln.items {
			if it.click.Hovered() {
				return it, "", false
			}
		}
		if !ln.heading {
			continue
		}
		for _, h := range append([]line{ln}, ln.heads...) {
			if c := l.heads[h.group]; c != nil && c.Hovered() {
				return nil, h.group, true
			}
		}
	}
	return nil, "", false
}

// target finds the place under the mouse in what the last frame showed.
func (l *library) target(at f32.Point) spot {
	p := at.Round()
	if l.cell == 0 || !p.In(image.Rectangle{Max: l.size}) {
		return spot{}
	}
	first := l.list.Position.First
	last := min(first+l.list.Position.Count, len(l.lines)) - 1
	head := -1
	for i := min(first, last); i >= 0 && head < 0; i-- {
		if l.lines[i].heading {
			head = i
		}
	}
	top := -l.list.Position.Offset
	for i := first; i <= last; i++ {
		ln, bottom := l.lines[i], top+l.tall[i]
		if ln.heading {
			head = i
		}
		if p.Y >= bottom && i < last {
			top = bottom
			continue
		}
		s := spot{ok: true}
		if head >= 0 { // of the groups that share the line, the one in this column
			s.group = l.lines[head].group
			for _, h := range l.lines[head].heads {
				if p.X >= h.at*l.cell {
					s.group = h.group
				}
			}
		}
		if ln.heading {
			return s
		}
		for k, it := range ln.items {
			if it.Group != s.group {
				continue
			}
			x := ln.cols[k] * l.cell
			after := p.X >= x+l.cell/2
			s.placed, s.before = true, it.ID
			if after {
				s.before = l.next(it)
				x += l.cell
			}
			x -= 8 // in the space between them, or in the margin
			s.mark = image.Rect(x, max(top, 0), x+3, min(bottom, l.size.Y))
			if !after {
				break
			}
		}
		return s
	}
	return spot{}
}

// next returns the instance after one in its group, as shown.
func (l *library) next(it *instanceItem) string {
	found := false
	for _, ln := range l.lines {
		for _, other := range ln.items {
			if found && other.Group == it.Group {
				return other.ID
			}
			found = found || other == it
		}
	}
	return ""
}

// drop puts down what was carried. Giving an instance a place among others
// starts from the order on the screen and makes it the user's own.
func (l *library) drop(a *App, d carried, to spot) {
	if !to.ok {
		return
	}
	if d.it == nil {
		l.moveGroup(a, d.group, to.group)
		return
	}
	same := d.it.Group == to.group
	if to.placed && !(same && (to.before == d.it.ID || to.before == l.next(d.it))) {
		var order []string
		for _, it := range l.sorted(a) {
			if it.ID != d.it.ID {
				order = append(order, it.ID)
			}
		}
		i := slices.Index(order, to.before)
		if i < 0 {
			i = len(order)
		}
		a.settings.Order, a.settings.Sort = slices.Insert(order, i, d.it.ID), "own"
		a.saveSettings()
	}
	if !same {
		l.setGroup(a, d.it.ID, to.group)
	}
}

// moveGroup gives a group the place of another one, or the last if that is the
// one for instances without a group.
func (l *library) moveGroup(a *App, name, to string) {
	groups := l.groups(a.settings.Groups)
	i, j := slices.Index(groups, name), slices.Index(groups, to)
	if i < 0 || i == j {
		return
	}
	if j < 0 {
		j = len(groups) - 1
	}
	a.settings.Groups = slices.Insert(slices.Delete(groups, i, i+1), j, name)
	a.saveSettings()
}

// carry draws what the mouse is moving and where it would go. Near the upper
// and lower edge it scrolls.
func (l *library) carry(gtx layout.Context, a *App) {
	d, t := &l.drag, a.theme
	if !d.on {
		l.goal = spot{}
		return
	}
	goal := l.target(d.at)
	if goal.ok != l.goal.ok || goal.group != l.goal.group {
		gtx.Execute(op.InvalidateCmd{}) // the headings show it
	}
	l.goal = goal
	if goal.placed && d.it != nil {
		sheet(gtx, gold, goal.mark)
	}

	p, edge, step := &l.list.Position, float32(gtx.Dp(36)), gtx.Dp(7)
	if d.at.Y < edge && (p.First > 0 || p.Offset > 0) {
		p.Offset -= step
		again(gtx)
	} else if d.at.Y > float32(l.size.Y)-edge && p.BeforeEnd {
		p.Offset += step
		again(gtx)
	}

	m := op.Record(gtx.Ops)
	chip := gtx
	chip.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(240), gtx.Dp(60))}
	size := pad(7, 9, func(gtx layout.Context) layout.Dimensions {
		name, picture := d.group, iconGroup.layout(20, mist)
		if d.it != nil {
			name, picture = d.it.Name, func(gtx layout.Context) layout.Dimensions {
				side := image.Pt(gtx.Dp(28), gtx.Dp(28))
				a.instancePicture(gtx, d.it, side, false)
				return layout.Dimensions{Size: side}
			}
		}
		return row(gtx, layout.Rigid(picture), gap(10), layout.Rigid(t.strong(label, white, name)))
	})(chip).Size
	call := m.Stop()
	at := d.at.Round().Add(image.Pt(gtx.Dp(12), gtx.Dp(12)))
	at = image.Pt(max(min(at.X, l.size.X-size.X), 0), max(min(at.Y, l.size.Y-size.Y), 0))
	off := op.Offset(at).Push(gtx.Ops)
	sheet(gtx, dialogFace, image.Rectangle{Max: size})
	hairline(gtx, alpha(mist, 0x90), image.Rectangle{Max: size})
	call.Add(gtx.Ops)
	off.Pop()

	defer clip.Rect{Max: l.size}.Push(gtx.Ops).Pop()
	pointer.CursorGrabbing.Add(gtx.Ops)
}

// spaceMenu is what a right-click beside the instances opens, or one on the
// heading of a group.
func (l *library) spaceMenu(a *App, group string) {
	do := []action{
		{name: lang.T("New instance"), icon: &iconPlus, do: func() { openFormIn(a, group) }},
		{name: lang.T("New group"), icon: &iconGroup, do: func() { l.newGroup(a, nil) }},
	}
	if group != "" {
		do = append(do,
			action{name: lang.T("Rename group"), icon: &iconPencil, do: func() { l.renameGroup(a, group) }},
			action{name: lang.T("Delete group"), icon: &iconTrash, do: func() { l.deleteGroup(a, group) }})
	}
	if len(l.groups(a.settings.Groups)) > 0 {
		to, name := "below", lang.T("Groups below each other")
		if a.settings.GroupLayout == to {
			to, name = "beside", lang.T("Groups side by side")
		}
		do = append(do, action{name: name, icon: &iconLines, do: func() {
			a.settings.GroupLayout = to
			a.saveSettings()
		}})
	}
	clicks := make([]clickable, len(do))
	a.showMenu(func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, len(do))
		for i := range do {
			if clicks[i].Clicked(gtx) {
				a.modal = nil
				do[i].do()
				gtx.Execute(op.InvalidateCmd{})
			}
			children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.theme.actionRow(gtx, &clicks[i], do[i])
			})
		}
		return width(a.theme.fit(230), func(gtx layout.Context) layout.Dimensions { return column(gtx, children...) })(gtx)
	})
}
