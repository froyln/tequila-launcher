package ui

import (
	"image"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/core"
)

// posterWidth is the column on the right of the library. It shows the world
// of the selected instance and everything that can be done with it.
const posterWidth = unit.Dp(340)

// doubleClick is more patient than the toolkit's own 200 ms.
const doubleClick = 450 * time.Millisecond

// library is the main page: all instances on the left, the selected one on
// the right.
type library struct {
	items    []*instanceItem
	selected string // instance ID
	loaded   bool

	search widget.Editor
	create clickable
	first  clickable
	list   widget.List
	last   string // instance clicked last, to notice a double click
	lastAt time.Time
	heads  map[string]*clickable // group headings
	lines  []line                // what the last frame showed

	play          clickable
	panel, menu   [4]clickable // the same actions beside the grid and on right-click
	confirm, keep clickable
}

type instanceItem struct {
	core.Instance
	world world
	click clickable
	right struct{ _ byte } // event tag for the right mouse button
	mods  int
	saves int
}

// line is one row of the grid: a group heading or some instances.
type line struct {
	heading bool
	group   string
	count   int
	items   []*instanceItem
}

// reload reads the instances from disk again.
func (l *library) reload(a *App) {
	a.async(func() func() {
		list, err := a.dir.ListInstances()
		items := make([]*instanceItem, len(list))
		for i, in := range list {
			it := &instanceItem{Instance: in, world: worldOf(in)}
			it.mods, it.saves = a.dir.Contents(in.ID)
			items[i] = it
		}
		return func() {
			// Keep what is on screen, or a click under way would be lost.
			for i, it := range items {
				if j := slices.IndexFunc(l.items, func(old *instanceItem) bool { return old.ID == it.ID }); j >= 0 {
					old := l.items[j]
					old.Instance, old.world, old.mods, old.saves = it.Instance, it.world, it.mods, it.saves
					items[i] = old
				}
			}
			l.items, l.loaded = items, true
			if l.current() == nil && len(items) > 0 {
				l.selected = items[0].ID
			}
			if err != nil {
				a.fail(err.Error())
			}
		}
	})
}

func (l *library) current() *instanceItem {
	for _, it := range l.items {
		if it.ID == l.selected {
			return it
		}
	}
	return nil
}

// groups returns the names of all groups in use, sorted.
func (l *library) groups() []string {
	var names []string
	for _, it := range l.items {
		if it.Group != "" && !slices.Contains(names, it.Group) {
			names = append(names, it.Group)
		}
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return names
}

// arrange sorts the instances that match the search into lines. Headings
// appear once there is a group. Searching looks inside closed groups too.
func (l *library) arrange(cols int, closed []string) {
	text := strings.ToLower(strings.TrimSpace(l.search.Text()))
	groups := l.groups()
	l.lines = l.lines[:0]
	for _, g := range append(groups, "") {
		var in []*instanceItem
		for _, it := range l.items {
			if it.Group == g && strings.Contains(strings.ToLower(it.Name+" "+describe(it.Instance)), text) {
				in = append(in, it)
			}
		}
		if len(in) == 0 {
			continue
		}
		if len(groups) > 0 {
			l.lines = append(l.lines, line{heading: true, group: g, count: len(in)})
			if text == "" && slices.Contains(closed, g) {
				continue
			}
		}
		for some := range slices.Chunk(in, cols) {
			l.lines = append(l.lines, line{items: some})
		}
	}
}

// move changes the selection with the arrow keys and keeps it in view.
func (l *library) move(dx, dy int) {
	var rows []int // indices of lines holding instances
	r, c := -1, 0
	for i, ln := range l.lines {
		if ln.heading {
			continue
		}
		for j, it := range ln.items {
			if it.ID == l.selected {
				r, c = len(rows), j
			}
		}
		rows = append(rows, i)
	}
	if len(rows) == 0 {
		return
	}
	if r < 0 { // the selection is hidden: start at the top
		r = 0
	} else if c += dx; c < 0 && r > 0 {
		r--
		c = len(l.lines[rows[r]].items) - 1
	} else if c >= len(l.lines[rows[r]].items) && r < len(rows)-1 {
		r, c = r+1, 0
	} else {
		r = min(max(r+dy, 0), len(rows)-1)
	}
	at := rows[r]
	items := l.lines[at].items
	l.selected = items[min(max(c, 0), len(items)-1)].ID
	if p := l.list.Position; at <= p.First {
		l.list.ScrollTo(max(at-1, 0)) // with its heading
	} else if last := p.First + p.Count - 1; at >= last {
		l.list.ScrollTo(p.First + at - last + 1)
	}
}

// action is something that can be done with an instance.
type action struct {
	name, keys string
	icon       *icon
	do         func()
}

func (l *library) actions(a *App, it *instanceItem) [4]action {
	return [4]action{
		{"Edit", "F2", &iconPencil, func() { openForm(a, &it.Instance) }},
		{"Open folder", "Ctrl+O", &iconFolder, func() { a.open(a.dir.GameDir(it.ID)) }},
		{"Duplicate", "Ctrl+D", &iconCopy, func() { l.duplicate(a, it) }},
		{"Move to trash", "Delete", &iconTrash, func() {
			a.showModal(func(gtx layout.Context) layout.Dimensions { return l.confirmTrash(gtx, a, it) })
		}},
	}
}

const notReady = "The launcher cannot start the game yet. That is the next thing being built."

func (l *library) launch(a *App) {
	a.say(notReady)
}

func (l *library) duplicate(a *App, it *instanceItem) {
	a.say("Copying " + it.Name + ".")
	a.async(func() func() {
		in, err := a.dir.CopyInstance(it.Instance)
		return func() {
			if err != nil {
				a.fail("Could not copy " + it.Name + ". " + err.Error())
				return
			}
			a.say("Made " + in.Name + ".")
			l.selected = in.ID
			l.reload(a)
		}
	})
}

func (l *library) update(gtx layout.Context, a *App) {
	if l.create.Clicked(gtx) || l.first.Clicked(gtx) {
		openForm(a, nil)
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	for name, c := range l.heads {
		if c.Clicked(gtx) {
			closed := &a.settings.Collapsed
			if i := slices.Index(*closed, name); i >= 0 {
				*closed = slices.Delete(slices.Clone(*closed), i, i+1)
			} else {
				*closed = append(slices.Clone(*closed), name)
			}
			a.saveSettings()
		}
	}
	for _, it := range l.items {
		for it.click.Clicked(gtx) {
			l.selected = it.ID
			gtx.Execute(key.FocusCmd{}) // so that Enter means Play from here on
			if l.last == it.ID && gtx.Now.Sub(l.lastAt) < doubleClick {
				l.launch(a)
				l.last = "" // a third click starts over
			} else {
				l.last, l.lastAt = it.ID, gtx.Now
			}
		}
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: &it.right, Kinds: pointer.Press})
			if !ok {
				break
			}
			if e, ok := ev.(pointer.Event); ok && e.Buttons == pointer.ButtonSecondary {
				l.selected = it.ID
				a.showMenu(func(gtx layout.Context) layout.Dimensions { return l.layoutMenu(gtx, a, it) })
			}
		}
	}

	l.search.SingleLine, l.search.Submit = true, true
	for {
		ev, ok := l.search.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			gtx.Execute(key.FocusCmd{})
			l.selected = "" // the first match
			l.move(0, 0)
		}
	}
	if chord(gtx, "F") {
		gtx.Execute(key.FocusCmd{Tag: &l.search})
	}
	if pressed(gtx, key.NameEscape) != "" {
		l.search.SetText("")
		gtx.Execute(key.FocusCmd{})
	}

	it := l.current()
	if it == nil {
		return
	}
	do := l.actions(a, it)
	for i := range do {
		if l.panel[i].Clicked(gtx) {
			do[i].do()
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	if l.play.Clicked(gtx) {
		l.launch(a)
	}
	if gtx.Focused(&l.search) {
		return // the keys below belong to the text
	}
	switch pressed(gtx, key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameDownArrow,
		key.NameReturn, key.NameEnter, key.NameF2, key.NameDeleteForward) {
	case key.NameLeftArrow:
		l.move(-1, 0)
	case key.NameRightArrow:
		l.move(1, 0)
	case key.NameUpArrow:
		l.move(0, -1)
	case key.NameDownArrow:
		l.move(0, 1)
	case key.NameReturn, key.NameEnter:
		l.launch(a)
	case key.NameF2:
		do[0].do()
	case key.NameDeleteForward:
		do[3].do()
	}
	if chord(gtx, "O") {
		do[1].do()
	}
	if chord(gtx, "D") {
		do[2].do()
	}
}

func (l *library) layout(gtx layout.Context, a *App) layout.Dimensions {
	l.update(gtx, a)
	size := gtx.Constraints.Max
	if !l.loaded || a.page != pageLibrary {
		return layout.Dimensions{Size: size}
	}
	return layout.Flex{}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 12, Left: 24, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return column(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return l.toolbar(gtx, a) }),
					gap(16),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return l.grid(gtx, a) }))
			})
		}),
		layout.Rigid(width(posterWidth, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = gtx.Constraints.Max
			if it := l.current(); it != nil {
				l.poster(gtx, a, it)
			}
			return layout.Dimensions{Size: gtx.Constraints.Max}
		})),
	)
}

func (l *library) toolbar(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	return row(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &l.create, gold, &iconPlus, "New instance")
		}),
		gap(12),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return t.input(gtx, &l.search, &iconSearch, "Search instances")
		}),
		gap(12),
	)
}

func (l *library) grid(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	if len(l.items) == 0 {
		return t.message(gtx, "Start digging", "An instance is its own copy of Minecraft, with its own version, mods and worlds. Make your first one.", func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &l.first, gold, &iconPlus, "Make an instance")
		})
	}
	space := gtx.Dp(12)
	cols := max((gtx.Constraints.Max.X)/(gtx.Dp(168)+space), 1)
	w := gtx.Constraints.Max.X/cols - space // leaves room before the scrollbar
	l.arrange(cols, a.settings.Collapsed)
	if len(l.lines) == 0 {
		return t.message(gtx, "Nothing matches", "No instance has that name, version or loader.", nil)
	}
	return t.list(gtx, &l.list, len(l.lines), func(gtx layout.Context, i int) layout.Dimensions {
		ln := l.lines[i]
		if ln.heading {
			return l.heading(gtx, a, ln)
		}
		return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, len(ln.items))
			for i, it := range ln.items {
				children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
					return l.tile(gtx, a, it)
				})
			}
			return layout.Flex{Gap: space}.Layout(gtx, children...)
		})
	})
}

func (l *library) heading(gtx layout.Context, a *App, ln line) layout.Dimensions {
	t := a.theme
	if l.heads == nil {
		l.heads = map[string]*clickable{}
	}
	c := l.heads[ln.group]
	if c == nil {
		c = new(clickable)
		l.heads[ln.group] = c
	}
	name, arrow := ln.group, &iconOpen
	if name == "" {
		name = "Other instances"
	}
	if slices.Contains(a.settings.Collapsed, ln.group) {
		arrow = &iconClosed
	}
	fg := rgb(0xe6e0ef)
	if c.Hovered() {
		fg = white
	}
	return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return c.layout(gtx, "Group "+name, pad(4, 0, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(arrow.layout(12, gold)), gap(10),
				layout.Rigid(t.pixel(24, fg, name)), gap(10),
				layout.Rigid(t.lit(small, mist, strconv.Itoa(ln.count))), gap(12))
		}))
	})
}

func (l *library) tile(gtx layout.Context, a *App, it *instanceItem) layout.Dimensions {
	t := a.theme
	chosen := it.ID == l.selected
	return it.click.layout(gtx, it.Name, func(gtx layout.Context) layout.Dimensions {
		semantic.SelectedOp(chosen).Add(gtx.Ops)
		m := op.Record(gtx.Ops)
		d := column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.X/2)
				if p := a.thumb(it.world, true); p != nil {
					return cover(gtx, p.img, size)
				}
				return layout.Dimensions{Size: size}
			}),
			layout.Rigid(pad(5, 9, func(gtx layout.Context) layout.Dimensions {
				return column(gtx,
					layout.Rigid(t.pixel(label, white, it.Name)),
					layout.Rigid(t.text(small, regular, mist, describe(it.Instance))))
			})),
		)
		call := m.Stop()
		box := image.Rectangle{Max: d.Size}
		face, edge, thick := obsidian, hollow, gtx.Dp(px)
		if it.click.Hovered() {
			face, edge = pebble, stone
		}
		if chosen {
			face, edge, thick = pebble, gold, 2*thick
		}
		fill(gtx, face, box)
		call.Add(gtx.Ops)
		frame(gtx, edge, box, thick)
		defer clip.Rect(box).Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, &it.right)
		return d
	})
}

// poster lists the selected instance's details and actions. The backdrop has
// already drawn its world behind them.
func (l *library) poster(gtx layout.Context, a *App, it *instanceItem) {
	t := a.theme
	layout.S.Layout(gtx, pad(20, 24, func(gtx layout.Context) layout.Dimensions {
		do := l.actions(a, it)
		children := []layout.FlexChild{
			layout.Rigid(t.pixels(3, 38, white, it.Name)),
			gap(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return row(gtx, fact(t, &iconCube, describe(it.Instance)), fact(t, &iconMemory, memory(it.MemoryMB)))
			}),
			gap(4),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return row(gtx, fact(t, &iconJar, plural(it.mods, "mod")), fact(t, &iconGlobe, plural(it.saves, "world")))
			}),
			gap(16),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return l.play.block(gtx, "Play "+it.Name, gold, 9, 30, func(gtx layout.Context) layout.Dimensions {
					return row(gtx, layout.Rigid(iconPlay.layout(24, umber)), gap(14), layout.Rigid(t.pixel(38, umber, "Play")))
				})
			}),
			gap(10),
		}
		for i := range do {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.actionRow(gtx, &l.panel[i], do[i], alpha(obsidian, 0xd8))
			}))
		}
		return column(gtx, children...)
	}))
}

// layoutMenu is what a right-click on an instance opens.
func (l *library) layoutMenu(gtx layout.Context, a *App, it *instanceItem) layout.Dimensions {
	do := l.actions(a, it)
	for i := range do {
		if l.menu[i].Clicked(gtx) {
			a.modal = nil
			do[i].do()
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	return width(230, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, len(do))
		for i := range do {
			children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.theme.actionRow(gtx, &l.menu[i], do[i], obsidian)
			})
		}
		return column(gtx, children...)
	})(gtx)
}

// actionRow draws an action as an icon, its name and its keyboard shortcut.
func (t *theme) actionRow(gtx layout.Context, c *clickable, do action, face color.NRGBA) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return c.layout(gtx, do.name, func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if c.Hovered() {
				face = stone
			}
			fill(gtx, face, image.Rectangle{Max: gtx.Constraints.Min})
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}, pad(7, 14, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(do.icon.layout(12, gold)), gap(14),
				layout.Flexed(1, t.pixel(label, white, do.name)),
				layout.Rigid(t.text(small, regular, mist, do.keys)))
		}))
	})
}

func describe(in core.Instance) string {
	if in.Loader == core.Vanilla {
		return "Minecraft " + in.GameVersion
	}
	return in.Loader.String() + " " + in.GameVersion
}

func memory(mb int) string {
	return strconv.FormatFloat(float64(mb)/1024, 'f', -1, 64) + " GB"
}

// fact is a small icon with a few words. Facts share a row equally.
func fact(t *theme, ic *icon, s string) layout.FlexChild {
	return layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return row(gtx, layout.Rigid(ic.layout(12, gold)), gap(8), layout.Flexed(1, t.lit(16, white, s)))
	})
}

func plural(n int, noun string) string {
	switch n {
	case 0:
		return "No " + noun + "s"
	case 1:
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func (l *library) confirmTrash(gtx layout.Context, a *App, it *instanceItem) layout.Dimensions {
	if l.keep.Clicked(gtx) {
		a.modal = nil
	}
	if l.confirm.Clicked(gtx) {
		a.modal = nil
		a.async(func() func() {
			_, err := a.dir.DeleteInstance(it.ID)
			return func() {
				if err != nil {
					a.fail("Could not move " + it.Name + " to the trash. " + err.Error())
					return
				}
				a.say("Moved " + it.Name + " to the trash folder.")
				l.reload(a)
			}
		})
	}
	return a.dialog(gtx, "Move "+it.Name+" to the trash?",
		"Its worlds, mods and settings go with it. You can still get them back from the trash folder in the launcher's data folder.",
		&l.keep, "Keep it", &l.confirm, "Move to trash")
}
