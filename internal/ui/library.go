package ui

import (
	"cmp"
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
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

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/mods"
	"github.com/froyln/tequila-launcher/internal/scene"
)

const (
	// doubleClick is more patient than the toolkit's own 200 ms.
	doubleClick = 450 * time.Millisecond
	// panelDelay leaves the tiles in place for the second click of most people.
	panelDelay = 220 * time.Millisecond
)

// library is the main page: all instances, and the selected one in the
// panel beside them.
type library struct {
	browse, bring clickable // beside first, while there are no instances
	items         []*instanceItem
	selected      string // instance ID
	loaded        bool
	turn          int // of the last reload

	search widget.Editor
	create clickable
	sortBy clickable
	pack   clickable // the modpack being installed
	first  clickable
	list   widget.List
	lastAt time.Time             // when a tile was clicked last
	heads  map[string]*clickable // group headings
	lines  []line                // what the last frame showed

	panel, menu [11]clickable    // the same actions beside the grid and on right-click
	logBeside   clickable        // the Log button beside Stop
	empty       struct{ _ byte } // event tag for the space around the tiles
	leaving     *instanceItem    // still in the panel while it slides out
	lastIn      f32.Point        // where the click that opened the panel was
	second      struct{ _ byte } // event tag for the click after that
	openAt      time.Time        // the panel waits for a possible second click

	drag carried     // what the mouse is moving
	goal spot        // where it would go
	cell int         // the width of a column and the space after it
	tall []int       // the height of each line on screen
	size image.Point // of the grid
	show string      // a new group to scroll to
}

type instanceItem struct {
	core.Instance
	world world
	click clickable
	play  clickable        // on its picture, when there is no panel
	right struct{ _ byte } // event tag for the right mouse button
	mods  int
	saves int
	shot  string // the newest screenshot
}

// line is one row of the grid: a group heading or some instances.
type line struct {
	heading bool
	group   string
	count   int
	at      int // the column it starts in
	items   []*instanceItem
	cols    []int  // the column of each item
	bare    []int  // the columns where a group without instances starts
	heads   []line // headings of groups that share the line
}

// reload reads the instances from disk again. It has to follow every change to
// them, as that also drops what an earlier reload has read before the change.
func (l *library) reload(a *App) {
	last := a.turn(&l.turn)
	a.async(func() func() {
		list, err := a.dir.ListInstances()
		items := make([]*instanceItem, len(list))
		slots := make(chan struct{}, 4) // it is the disk that takes its time
		var wg sync.WaitGroup
		for i, in := range list {
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				it := &instanceItem{Instance: in, world: worldOf(in)}
				it.mods, it.saves = a.dir.Contents(in.ID)
				if shots := a.dir.Shots(in.ID); len(shots) > 0 {
					it.shot = shots[0].Path
				}
				items[i] = it
			})
		}
		wg.Wait()
		return func() {
			if !last() {
				return
			}
			// Keep what is on screen, or a click under way would be lost.
			for i, it := range items {
				if j := slices.IndexFunc(l.items, func(old *instanceItem) bool { return old.ID == it.ID }); j >= 0 {
					old := l.items[j]
					old.Instance, old.world, old.mods, old.saves, old.shot = it.Instance, it.world, it.mods, it.saves, it.shot
					items[i] = old
				}
			}
			l.items, l.loaded = items, true
			// A group stays when its last instance leaves.
			if all := l.groups(a.settings.Groups); len(all) > len(a.settings.Groups) {
				a.settings.Groups = all
				a.saveSettings()
			}
			if err != nil {
				a.fail(err.Error())
			}
		}
	})
}

// found reports whether an instance matches the search.
func (l *library) found(it *instanceItem) bool {
	text := strings.ToLower(strings.TrimSpace(l.search.Text()))
	if text == "" {
		return true // all instances are asked about on every frame
	}
	return strings.Contains(strings.ToLower(it.Name+" "+describe(it.Instance)), text)
}

func (l *library) current() *instanceItem {
	for _, it := range l.items {
		if it.ID == l.selected && l.found(it) {
			return it
		}
	}
	return nil
}

// groups returns the names of all groups: those that are known, in the user's
// order, and then any others in use.
func (l *library) groups(known []string) []string {
	var names []string
	for _, it := range l.items {
		if it.Group != "" && !slices.Contains(known, it.Group) && !slices.Contains(names, it.Group) {
			names = append(names, it.Group)
		}
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return append(slices.Clone(known), names...)
}

// arrange sorts the instances that match the search into lines. Headings
// appear once there is a group. Searching looks inside closed groups too.
func (l *library) arrange(all []*instanceItem, cols, least int, known, closed []string) {
	text := strings.ToLower(strings.TrimSpace(l.search.Text()))
	groups := l.groups(known)
	l.lines = l.lines[:0]
	used := cols // of the last line
	for _, g := range append(groups, "") {
		var in []*instanceItem
		for _, it := range all {
			if it.Group == g && l.found(it) {
				in = append(in, it)
			}
		}
		if len(in) == 0 && (text != "" || g == "" && (l.drag.it == nil || !l.drag.on || len(groups) == 0)) {
			continue // while an instance is moved, it can also leave its group
		}
		head, shut := line{heading: true, group: g, count: len(in)}, false
		if len(groups) > 0 {
			shut = text == "" && slices.Contains(closed, g)
			// Small groups stand side by side.
			if need := max(len(in), least); !shut && used+need <= cols {
				n := len(l.lines)
				head.at = used
				l.lines[n-2].heads = append(l.lines[n-2].heads, head)
				for i, it := range in {
					l.lines[n-1].items = append(l.lines[n-1].items, it)
					l.lines[n-1].cols = append(l.lines[n-1].cols, used+i)
				}
				if len(in) == 0 {
					l.lines[n-1].bare = append(l.lines[n-1].bare, used)
				}
				used += need
				continue
			}
			l.lines = append(l.lines, head)
			used = cols
			if shut {
				continue
			}
			if len(in) <= cols {
				used = max(len(in), least)
			}
			if len(in) == 0 {
				l.lines = append(l.lines, line{bare: []int{0}})
			}
		}
		for some := range slices.Chunk(in, cols) {
			ln := line{items: slices.Clone(some)}
			for i := range some {
				ln.cols = append(ln.cols, i)
			}
			l.lines = append(l.lines, ln)
		}
	}
}

// move changes the selection with the arrow keys and keeps it in view.
func (l *library) move(dx, dy int) {
	var rows []int // indices of lines holding instances
	r, c := -1, 0
	for i, ln := range l.lines {
		if len(ln.items) == 0 {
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
		// Up and down go to whatever is nearest to the same column.
		from := l.lines[rows[r]].cols[c]
		r = min(max(r+dy, 0), len(rows)-1)
		c = 0
		for i, col := range l.lines[rows[r]].cols {
			if col <= from {
				c = i
			}
		}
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

// actionIDs name the actions in the settings, in the order of actions.
var actionIDs = [11]string{"Play", "Mods and packs", "Worlds", "Edit", "Change group", "Open folder", "Screenshots", "Duplicate", "Export modpack", "Log", "Move to trash"}

func (l *library) actions(a *App, it *instanceItem) [11]action {
	return [11]action{
		l.playAction(a, it),
		{lang.T("Mods and packs"), "Ctrl+M", &iconCube, func() { a.openContents(it) }},
		{lang.T("Worlds"), "", &iconWorld, func() { a.openSaves(it) }},
		{lang.T("Edit"), "F2", &iconPencil, func() { openForm(a, &it.Instance) }},
		{lang.T("Change group"), "", &iconGroup, func() { l.chooseGroup(a, it) }},
		{lang.T("Open folder"), "Ctrl+O", &iconFolder, func() { a.open(a.dir.GameDir(it.ID)) }},
		{lang.T("Screenshots"), "", &iconPicture, func() {
			a.shots.search.SetText(it.Name)
			a.goTo(pageShots)
		}},
		{lang.T("Duplicate"), "Ctrl+D", &iconCopy, func() { l.duplicate(a, it) }},
		{lang.T("Export modpack"), "", &iconShare, func() { a.openExport(it) }},
		{lang.T("Log"), "", &iconLines, func() { a.showLog(it.ID, lang.T("Log of %s", it.Name), false) }},
		{lang.T("Move to trash"), "Delete", &iconTrash, func() {
			if a.active(it.ID) != nil {
				a.say(lang.T("%s is in use. Stop it first.", it.Name))
				return
			}
			a.ask(lang.T("Move %s to the trash?", it.Name),
				lang.T("Its worlds, mods and settings go with it. You can put it back from the trash, which is in Settings under Files."),
				lang.T("Keep it"), lang.T("Move to trash"), func() { l.remove(a, it) })
		}},
	}
}

// has reports whether an action makes sense at the moment.
func (a *App) has(it *instanceItem, id string) bool {
	return id != "Log" || a.runs[it.ID] != nil && a.runs[it.ID].game != nil
}

func (l *library) duplicate(a *App, it *instanceItem) {
	if a.active(it.ID) != nil { // its worlds could be half saved
		a.say(lang.T("%s is in use. Stop it first.", it.Name))
		return
	}
	if a.occupied(&it.Instance) {
		return
	}
	a.say(lang.T("Copying %s.", it.Name))
	key := jobKey(it.ID, "", "copy")
	ctx, j := a.begin(key, "")
	a.async(func() func() {
		defer j.cancel()
		in, err := a.dir.CopyInstance(ctx, it.Instance)
		if err == nil {
			_, _ = mods.Share(ctx, a.dir, in.ID, &j.Job) // only saves space
		}
		return func() {
			delete(a.jobs, key)
			if err != nil {
				a.fail(lang.T("Could not copy %s. %s", it.Name, err.Error()))
				return
			}
			a.say(lang.T("Made %s.", in.Name))
			l.selected = in.ID
			l.reload(a)
		}
	})
}

func (l *library) update(gtx layout.Context, a *App) {
	for _, r := range a.runs {
		if !r.over && r.game == nil {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(pollEvery)})
		}
	}
	if l.create.Clicked(gtx) || l.first.Clicked(gtx) {
		openForm(a, nil)
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	if l.browse.Clicked(gtx) {
		a.discover.find(a, nil, content.Modpack, "")
		return
	}
	if l.bring.Clicked(gtx) {
		a.openImport()
		return
	}
	if l.pack.Clicked(gtx) {
		if j := a.installing(); j != nil {
			a.stopPack(j)
		}
	}
	if l.sortBy.Clicked(gtx) {
		a.pickFrom(lang.All(orderNames...), l.order(a), func(i int) {
			a.settings.Sort = orders[i]
			a.saveSettings()
		})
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
			gtx.Execute(key.FocusCmd{}) // so that Enter means Play from here on
			if l.selected == it.ID && gtx.Now.Sub(l.lastAt) < doubleClick {
				l.launch(a, it)
				l.lastAt = time.Time{} // a third click starts over
				continue
			}
			if l.current() == nil && a.settings.Panel != "hidden" {
				// Opening the panel moves the tiles, so a second click would miss.
				l.openAt, l.lastIn = gtx.Now.Add(panelDelay), a.backdrop.mouse
				gtx.Execute(op.InvalidateCmd{At: l.openAt})
			}
			l.selected, l.lastAt = it.ID, gtx.Now
		}
		if it.play.Clicked(gtx) {
			l.selected, l.lastAt = it.ID, time.Time{}
			l.playAction(a, it).do()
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

	l.pointed(gtx, a)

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
		if l.drag.on {
			l.drag = carried{}
			gtx.Execute(op.InvalidateCmd{})
			return
		}
		if l.search.Len() == 0 {
			l.selected = ""
		}
		l.search.SetText("")
		gtx.Execute(key.FocusCmd{})
	}

	it := l.current()
	if it != nil {
		do := l.actions(a, it)
		if l.logBeside.Clicked(gtx) {
			a.showLog(it.ID, lang.T("Log of %s", it.Name), false)
		}
		for i := range do {
			if l.panel[i].Clicked(gtx) {
				do[i].do()
				gtx.Execute(op.InvalidateCmd{})
			}
		}
	}
	if gtx.Focused(&l.search) {
		return // the keys below belong to the text
	}
	act := -1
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
		act = 0
	case key.NameF2:
		act = 3
	case key.NameDeleteForward:
		act = 10
	}
	if chord(gtx, "M") {
		act = 1
	}
	if chord(gtx, "O") {
		act = 5
	}
	if chord(gtx, "D") {
		act = 7
	}
	if act == 0 && it != nil {
		l.launch(a, it) // never Stop, which is easy to hit by mistake
	} else if act > 0 && it != nil {
		l.actions(a, it)[act].do()
	}
}

// catchSecond lies over the window from when the panel opens until the time for
// a double click is up. The tiles have moved by then, so a second click at the
// same place would reach something else.
func (l *library) catchSecond(gtx layout.Context, a *App) {
	end := l.lastAt.Add(doubleClick)
	if l.openAt.IsZero() || gtx.Now.Before(l.openAt) || !gtx.Now.Before(end) {
		return
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &l.second, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Buttons == pointer.ButtonPrimary {
			if d := e.Position.Sub(l.lastIn); max(d.X, -d.X, d.Y, -d.Y) < float32(gtx.Dp(8)) {
				l.launch(a, l.current())
				l.lastAt = time.Time{}
			}
		}
	}
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &l.second)
	pointer.CursorPointer.Add(gtx.Ops)
	gtx.Execute(op.InvalidateCmd{At: end})
}

func (l *library) layout(gtx layout.Context, a *App) layout.Dimensions {
	l.update(gtx, a)
	size := gtx.Constraints.Max
	if !l.loaded || a.page != pageLibrary {
		return layout.Dimensions{Size: size}
	}
	layout.Inset{Top: 12, Left: 24, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if l.bareAll(a) {
					return layout.Dimensions{} // the message below has the only button needed
				}
				return layout.Inset{Bottom: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return l.toolbar(gtx, a) })
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
				event.Op(gtx.Ops, &l.empty)
				l.size = gtx.Constraints.Max
				d := l.grid(gtx, a)
				area.Pop()
				l.carry(gtx, a) // its line can be in the margin
				return d
			}))
	})
	return layout.Dimensions{Size: size}
}

var (
	orders     = []string{"name", "played", "time", "new", "version", "own"}
	orderNames = []string{"Name", "Last played", "Most played", "Newest", "Version", "My order"}
)

func (l *library) order(a *App) int { return max(slices.Index(orders, a.settings.Sort), 0) }

// sorted returns the instances in the order the user chose. They come sorted
// by name.
func (l *library) sorted(a *App) []*instanceItem {
	list := slices.Clone(l.items)
	switch orders[l.order(a)] {
	case "played":
		slices.SortStableFunc(list, func(x, y *instanceItem) int { return y.Played.Compare(x.Played) })
	case "time":
		slices.SortStableFunc(list, func(x, y *instanceItem) int { return cmp.Compare(y.PlayedSeconds, x.PlayedSeconds) })
	case "new":
		slices.SortStableFunc(list, func(x, y *instanceItem) int { return y.Created.Compare(x.Created) })
	case "version":
		slices.SortStableFunc(list, func(x, y *instanceItem) int { return content.CompareGames(y.GameVersion, x.GameVersion) })
	case "own":
		at := make(map[string]int, len(a.settings.Order))
		for i, id := range a.settings.Order {
			at[id] = i - len(a.settings.Order) // new ones are 0, and so the last
		}
		slices.SortStableFunc(list, func(x, y *instanceItem) int { return cmp.Compare(at[x.ID], at[y.ID]) })
	}
	return list
}

// packButton shows how far a modpack is. Clicking it can stop it.
func (l *library) packButton(gtx layout.Context, a *App, j *job) layout.Dimensions {
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(pollEvery)})
	return a.theme.button(gtx, &l.pack, stone, &iconGet, fmt.Sprintf("%s, %d%%", j.verb(), int(j.Part()*100)))
}

func (l *library) toolbar(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	create := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return t.button(gtx, &l.create, gold, &iconPlus, lang.T("New instance"))
	})
	search := layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return t.input(gtx, &l.search, &iconSearch, lang.T("Search instances"))
	})
	order := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return t.menuButton(gtx, &l.sortBy, lang.T("Sort"), lang.T(orderNames[l.order(a)]))
	})
	pack := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		j := a.installing()
		if j == nil {
			return layout.Dimensions{}
		}
		return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return l.packButton(gtx, a, j) })
	})
	if gtx.Constraints.Max.X < gtx.Dp(560) { // the search gets a row of its own
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return row(gtx, create, gap(8), order) }),
			gap(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return row(gtx, search, pack, gap(12)) }),
		)
	}
	return row(gtx, create, gap(12), search, gap(8), order, pack, gap(12))
}

// tileWidth is the least width of an instance in the grid.
func (a *App) tileWidth() unit.Dp {
	if a.minimal() {
		return a.iconSize() + 44
	}
	switch a.settings.Tiles {
	case "tiny":
		return 88
	case "small":
		return 124
	case "large":
		return 228
	case "huge":
		return 300
	}
	return 168
}

// bareAll reports whether there is nothing to show yet.
func (l *library) bareAll(a *App) bool { return len(l.items) == 0 && len(a.settings.Groups) == 0 }

func (l *library) grid(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	if j := a.installing(); j != nil && len(l.items) == 0 {
		return t.message(gtx, j.verb()+" "+j.pack, lang.T("It shows up here when it is done."), func(gtx layout.Context) layout.Dimensions { return l.packButton(gtx, a, j) })
	}
	if l.bareAll(a) {
		return t.message(gtx, lang.T("Start digging"), lang.T("An instance is its own copy of Minecraft, with its own version, mods and worlds. Make your first one."), func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X // as wide as each other
			return column(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &l.first, gold, &iconPlus, lang.T("Make an instance"))
				}), gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &l.browse, stone, &iconSearch, lang.T("Browse modpacks"))
				}), gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &l.bring, stone, &iconFolder, lang.T("Import from another launcher"))
				}))
		})
	}
	space := gtx.Dp(12)
	cols := max((gtx.Constraints.Max.X)/(gtx.Dp(a.tileWidth())+space), 1)
	w := gtx.Constraints.Max.X/cols - space // leaves room before the scrollbar
	// A heading needs room for its name, however small the tiles are.
	least := min((gtx.Dp(190)+w+space-1)/(w+space), cols)
	if a.settings.GroupLayout == "below" {
		least = cols // no room beside any
	}
	l.arrange(l.sorted(a), cols, least, a.settings.Groups, a.settings.Collapsed)
	l.cell, l.tall = w+space, append(l.tall[:0], make([]int, len(l.lines))...)
	if l.show != "" {
		for i, ln := range l.lines {
			if p := l.list.Position; slices.ContainsFunc(append(ln.heads, ln), func(h line) bool { return h.heading && h.group == l.show }) && (i < p.First || i+1 >= p.First+p.Count) {
				l.list.ScrollTo(i)
			}
		}
		l.show = ""
	}
	if len(l.lines) == 0 {
		return t.message(gtx, lang.T("Nothing matches"), lang.T("No instance has that name, version or loader."), nil)
	}
	return t.list(gtx, &l.list, len(l.lines), func(gtx layout.Context, i int) (d layout.Dimensions) {
		ln := l.lines[i]
		defer func() { l.tall[i] = d.Size.Y }()
		if ln.heading {
			for _, h := range ln.heads {
				off := op.Offset(image.Pt(h.at*(w+space), 0)).Push(gtx.Ops)
				l.heading(gtx, a, h)
				off.Pop()
			}
			return l.heading(gtx, a, ln)
		}
		return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			size := image.Pt(gtx.Constraints.Max.X, 0)
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
			for i, it := range ln.items {
				off := op.Offset(image.Pt(ln.cols[i]*(w+space), 0)).Push(gtx.Ops)
				if l.drag.on && l.drag.it == it {
					faint := paint.PushOpacity(gtx.Ops, 0.35)
					size.Y = max(size.Y, l.tile(gtx, a, it).Size.Y)
					faint.Pop()
				} else {
					size.Y = max(size.Y, l.tile(gtx, a, it).Size.Y)
				}
				off.Pop()
			}
			for _, col := range ln.bare {
				off := op.Offset(image.Pt(col*(w+space), 0)).Push(gtx.Ops)
				gtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(220), gtx.Dp(60))}
				d := layout.Inset{Top: 2, Left: 28, Bottom: 10}.Layout(gtx, t.text(small, regular, mist, lang.T("Drag instances here")))
				size.Y = max(size.Y, d.Size.Y)
				off.Pop()
			}
			return layout.Dimensions{Size: size}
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
		name = lang.T("Other instances")
	}
	if slices.Contains(a.settings.Collapsed, ln.group) {
		arrow = &iconClosed
	}
	fg := mist
	if c.Hovered() {
		fg = white
	}
	if l.drag.on && l.goal.ok && l.goal.group == ln.group {
		fg = gold // what is being moved goes here
	}
	gtx.Constraints.Min.X = 0 // or it would lie over those beside it
	return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		d := c.layout(gtx, lang.T("Group %s", name), pad(4, 0, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(arrow.layout(18, mist)), gap(10),
				layout.Rigid(t.strong(17, fg, name)), gap(10),
				layout.Rigid(t.text(small, medium, mist, strconv.Itoa(ln.count))), gap(12))
		}))
		if a.settings.GroupLayout == "below" {
			y := d.Size.Y / 2
			fill(gtx, alpha(mist, 0x30), image.Rect(d.Size.X, y, max(gtx.Constraints.Max.X-gtx.Dp(12), d.Size.X), y+max(gtx.Dp(1), 1)))
		}
		return d
	})
}

func (l *library) tile(gtx layout.Context, a *App, it *instanceItem) layout.Dimensions {
	if a.minimal() {
		return l.iconTile(gtx, a, it)
	}
	t := a.theme
	chosen := it.ID == l.selected
	return it.click.layout(gtx, it.Name, func(gtx layout.Context) layout.Dimensions {
		semantic.SelectedOp(chosen).Add(gtx.Ops)
		size := image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.X*9/16)
		a.instancePicture(gtx, it, size, chosen)
		a.corner(gtx, it, size, chosen)
		off := op.Offset(image.Pt(gtx.Dp(2), size.Y+gtx.Dp(8))).Push(gtx.Ops)
		gtx.Constraints.Max.X -= gtx.Dp(4)
		gtx.Constraints.Min = image.Point{}
		d := column(gtx,
			layout.Rigid(t.strongs(text.Start, 2, label, white, it.Name)),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if a.settings.Tiles == "tiny" {
					return layout.Dimensions{} // too narrow to read
				}
				if r := a.active(it.ID); r != nil {
					status, _ := r.status()
					return t.text(small, medium, gold, status)(gtx)
				}
				return t.text(small, regular, mist, describe(it.Instance))(gtx)
			}))
		off.Pop()
		box := image.Rect(0, 0, size.X, size.Y+d.Size.Y+gtx.Dp(12))
		defer clip.Rect(box).Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, &it.right)
		return layout.Dimensions{Size: box.Max}
	})
}

// instancePicture draws the picture of an instance in a rounded shape.
func (a *App) instancePicture(gtx layout.Context, it *instanceItem, size image.Point, chosen bool) {
	r := image.Rectangle{Max: size}
	p, focus := (*picture)(nil), float32(0.5)
	bad := it.Picture == ""
	if !bad {
		p, bad = a.own(it.Picture, tileSide)
	}
	if bad {
		p = a.thumb(it.world, true)
		if a.settings.Tiles == "huge" && !a.minimal() {
			p = a.small(it.world, true, size.X)
		}
		if size.X < size.Y*3/2 {
			focus = scene.Landmark(uint64(it.world.seed)) // a narrow part should have the building
		}
	}
	if p != nil {
		p.draw(gtx, round(gtx, r), focus)
	} else {
		sheet(gtx, pebble, r)
	}
	if chosen {
		frame(gtx, gold, r)
	} else if it.click.Hovered() {
		sheet(gtx, alpha(white, 0x18), r)
	}
}

// corner puts a Play button on the picture of an instance while the panel is
// off and the mouse is on it, or it is selected.
func (a *App) corner(gtx layout.Context, it *instanceItem, size image.Point, chosen bool) {
	r := a.active(it.ID)
	// How far it is, along an edge. A game that runs says so in words,
	// where there is room for them.
	if r != nil && (r.game == nil || a.minimal() || a.settings.Tiles == "tiny") {
		_, part := r.status()
		tall, edge := max(gtx.Dp(5), 2), min(gtx.Dp(8), size.X/10)
		at := image.Pt(edge, size.Y-tall-edge)
		if a.settings.Panel == "hidden" {
			at.Y = edge // the button is below
		}
		off := op.Offset(at).Push(gtx.Ops)
		bar(gtx, image.Pt(size.X-2*edge, tall), part)
		off.Pop()
	}
	if a.settings.Panel != "hidden" || !chosen && r == nil && !it.click.Hovered() {
		return
	}
	side, edge := min(gtx.Dp(34), size.Y*3/5), min(gtx.Dp(6), size.Y/12)
	defer op.Offset(size.Sub(image.Pt(side+edge, side+edge))).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(image.Pt(side, side))
	do, face, fg := a.library.playAction(a, it), gold, umber
	if r != nil || !a.playable() {
		face, fg = stone, white
		backing(gtx, image.Rectangle{Max: image.Pt(side, side)})
	}
	it.play.block(gtx, do.name+" "+it.Name, face, 0, 0, do.icon.layout(gtx.Metric.PxToDp(side*7/10), fg))
}

// layoutPanel lists the selected instance's details and actions below its
// picture.
func (l *library) layoutPanel(gtx layout.Context, a *App) layout.Dimensions {
	t, it, size := a.theme, a.featured(), gtx.Constraints.Max
	if it != nil {
		l.leaving = it
		if a.page == pageSettings {
			gtx = gtx.Disabled() // only a preview
		}
	} else if it = l.leaving; it == nil {
		return layout.Dimensions{}
	} else {
		gtx = gtx.Disabled() // only sliding out
	}
	top := image.Pt(size.X, min(size.X*9/16, size.Y/4))
	if a.minimal() {
		top.Y = size.X / 3
	}
	m := op.Record(gtx.Ops)
	d := pad(14, 14, func(gtx layout.Context) layout.Dimensions {
		do := l.actions(a, it)
		children := []layout.FlexChild{
			layout.Rigid(t.strongs(text.Start, 2, 18, white, it.Name)),
			gap(2),
		}
		shows := func(id string) bool { return !slices.Contains(a.settings.PanelHide, id) }
		if shows("version") {
			children = append(children, layout.Rigid(t.text(small, medium, mist, describe(it.Instance))))
		}
		var facts []string
		if shows("memory") {
			facts = append(facts, memory(it.MemoryMB))
		}
		if shows("mods") && it.mods > 0 {
			facts = append(facts, lang.Plural(it.mods, "mod"))
		}
		if shows("worlds") && it.saves > 0 {
			facts = append(facts, lang.Plural(it.saves, "world"))
		}
		if len(facts) > 0 {
			children = append(children, layout.Rigid(t.text(small, medium, mist, strings.Join(facts, ", "))))
		}
		if line := playTime(it.Instance, gtx.Now); line != "" && shows("played") {
			children = append(children, layout.Rigid(t.lines(0, small, medium, mist, line)))
		}
		children = append(children, gap(12),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return l.playButton(gtx, a, it, do[0])
			}),
			gap(10))
		for i := range do {
			if i == 0 || !shows(actionIDs[i]) || !a.has(it, actionIDs[i]) {
				continue
			}
			if r := a.active(it.ID); actionIDs[i] == "Log" && r != nil && r.game != nil {
				continue // it is beside Stop
			}
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.actionRow(gtx, &l.panel[i], do[i])
			}))
		}
		return column(gtx, children...)
	})(gtx)
	call := m.Stop()
	// In a low window the picture makes room, so that all actions can be reached.
	top.Y = max(min(top.Y, size.Y-d.Size.Y), 0)
	edge := gtx.Dp(unit.Dp(cardEdge))
	a.sharp(gtx, clip.RRect{Rect: image.Rectangle{Max: top}, NW: edge, NE: edge}, false)
	defer op.Offset(image.Pt(0, top.Y)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(size.X, top.Y+d.Size.Y)}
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
	return width(a.theme.fit(230), func(gtx layout.Context) layout.Dimensions {
		var children []layout.FlexChild
		for i := range do {
			if a.has(it, actionIDs[i]) {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.theme.actionRow(gtx, &l.menu[i], do[i])
				}))
			}
		}
		return column(gtx, children...)
	})(gtx)
}

// actionRow draws an action as an icon, its name and its keyboard shortcut.
func (t *theme) actionRow(gtx layout.Context, c *clickable, do action) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return c.layout(gtx, do.name, func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if c.Hovered() {
				sheet(gtx, alpha(white, 0x12), image.Rectangle{Max: gtx.Constraints.Min})
			}
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}, pad(7, 10, func(gtx layout.Context) layout.Dimensions {
			keys := "" // only when it helps, so that the list stays easy to read
			if c.Hovered() {
				keys = do.keys
			}
			return row(gtx, layout.Rigid(do.icon.layout(18, mist)), gap(12),
				layout.Flexed(1, t.strong(label, white, do.name)),
				layout.Rigid(t.text(small, regular, mist, keys)))
		}))
	})
}

func describe(in core.Instance) string {
	if in.Loader == core.Vanilla {
		return "Minecraft " + in.GameVersion
	}
	return in.Loader.String() + " " + in.GameVersion
}

// memoryTitle says how much there is to give, or that it would be too much.
func memoryTitle(mb int) string {
	all := core.ComputerMB()
	switch {
	case all == 0:
		return lang.T("Memory")
	case mb > all*3/4:
		return lang.T("Memory, too much")
	}
	return lang.T("Memory, of %s", memory(all))
}

func memory(mb int) string {
	return strconv.FormatFloat(float64(mb)/1024, 'f', -1, 64) + " GB"
}

func (l *library) remove(a *App, it *instanceItem) {
	if a.occupied(&it.Instance) {
		return
	}
	a.async(func() func() {
		_, err := a.dir.DeleteInstance(it.ID)
		return func() {
			if err != nil {
				a.fail(lang.T("Could not move %s to the trash. %s", it.Name, err.Error()))
				return
			}
			a.say(lang.T("Moved %s to the trash.", it.Name))
			l.reload(a)
		}
	})
}
