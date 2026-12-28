package ui

import (
	"image"
	"strconv"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/core"
)

// library holds the user's instances. Nine of them sit in the hotbar on the
// Play page, and the Instances page shows all.
type library struct {
	items    []*instanceItem
	selected string // instance ID
	loaded   bool

	slots         [9]clickable
	wheel         struct{} // event tag for scrolling through the hotbar
	scrolled      float32
	play          clickable
	folder, trash clickable
	all           clickable
	marker        glide // position of the frame around the selected slot
	first         clickable
	confirm, keep clickable

	list   widget.List
	create clickable
}

type instanceItem struct {
	core.Instance
	world world
	click clickable
	mods  int
	saves int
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
			l.items, l.loaded = items, true
			l.tidyHotbar(a)
			if err != nil {
				a.fail(err.Error())
			}
		}
	})
}

func (l *library) find(id string) *instanceItem {
	for _, it := range l.items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

func (l *library) current() *instanceItem { return l.find(l.selected) }

// slotOf returns the hotbar slot holding an instance, or -1.
func (a *App) slotOf(id string) int {
	for i, s := range a.settings.Hotbar {
		if s == id {
			return i
		}
	}
	return -1
}

// tidyHotbar clears slots whose instance is gone, puts new instances in free
// slots and makes sure something is selected.
func (l *library) tidyHotbar(a *App) {
	before := a.settings.Hotbar
	bar := &a.settings.Hotbar
	for i, id := range bar {
		if l.find(id) == nil {
			bar[i] = ""
		}
	}
	for _, it := range l.items {
		if free := a.slotOf(""); free >= 0 && a.slotOf(it.ID) < 0 {
			bar[free] = it.ID
		}
	}
	if *bar != before {
		a.saveSettings()
	}
	if l.current() == nil {
		l.selected = ""
		for _, id := range bar {
			if id != "" {
				l.selected = id
				break
			}
		}
	}
}

// assign puts an instance in a slot, trading places with what was there.
func (a *App) assign(id string, slot int) {
	bar := &a.settings.Hotbar
	if from := a.slotOf(id); from >= 0 {
		bar[from] = bar[slot]
	}
	bar[slot] = id
	a.saveSettings()
}

// step moves the selection to the next filled slot in a direction.
func (l *library) step(a *App, dir int) {
	n := len(a.settings.Hotbar)
	at := max(a.slotOf(l.selected), 0)
	for i := 1; i <= n; i++ {
		if id := a.settings.Hotbar[((at+dir*i)%n+n)%n]; id != "" {
			l.selected = id
			return
		}
	}
}

func (l *library) updatePlay(gtx layout.Context, a *App) {
	pick := func(i int) {
		if id := a.settings.Hotbar[i]; id != "" {
			l.selected = id
		} else {
			openCreate(a)
		}
	}
	for i := range l.slots {
		if l.slots[i].Clicked(gtx) {
			pick(i)
		}
	}
	switch k := pressed(gtx, append(digits, "E")...); k {
	case "":
	case "E":
		a.goTo(pageInstances)
	default:
		if i := int(k[0] - '1'); a.settings.Hotbar[i] != "" {
			pick(i)
		}
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &l.wheel, Kinds: pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -1000, Max: 1000}})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			l.scrolled += e.Scroll.Y
		}
	}
	// A notch of the wheel is large; a touchpad sends many small steps.
	if notch := float32(gtx.Dp(40)); l.scrolled > notch || l.scrolled < -notch {
		if l.scrolled > 0 {
			l.step(a, 1)
		} else {
			l.step(a, -1)
		}
		l.scrolled = 0
	}
	if l.all.Clicked(gtx) {
		a.goTo(pageInstances)
		gtx.Execute(op.InvalidateCmd{})
	}
	if l.first.Clicked(gtx) {
		openCreate(a)
	}
	it := l.current()
	if it == nil {
		return
	}
	if l.play.Clicked(gtx) {
		a.say("The launcher cannot start the game yet. That is the next thing being built.")
	}
	if l.folder.Clicked(gtx) {
		a.open(a.dir.GameDir(it.ID))
	}
	if l.trash.Clicked(gtx) {
		a.modal = func(gtx layout.Context) layout.Dimensions { return l.confirmTrash(gtx, a, it) }
	}
}

func (l *library) layoutPlay(gtx layout.Context, a *App) layout.Dimensions {
	l.updatePlay(gtx, a)
	size := gtx.Constraints.Max
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &l.wheel)
	area.Pop()
	if !l.loaded {
		return layout.Dimensions{Size: size}
	}
	t := a.theme
	layout.Flex{Axis: layout.Vertical, Spacing: layout.SpaceStart}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 32, Right: 32, Bottom: 34}.Layout(gtx, width(620, func(gtx layout.Context) layout.Dimensions {
				if it := l.current(); it != nil {
					return l.hero(gtx, a, it)
				}
				return column(gtx,
					layout.Rigid(t.pixel(hero, white, "Start digging")),
					gap(10),
					layout.Rigid(width(460, t.lines(0, 17, medium, white, "An instance is its own copy of Minecraft, with its own version, mods and saves. Your first one goes in slot 1."))),
					gap(20),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = 0
						return t.bigButton(gtx, &l.first, &iconPlus, "New instance")
					}))
			}))
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Bottom: 22}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.N.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return l.hotbar(gtx, a) })
			})
		}),
	)
	return layout.Dimensions{Size: size}
}

func (t *theme) bigButton(gtx layout.Context, c *clickable, ic *icon, name string) layout.Dimensions {
	return c.block(gtx, name, gold, 11, 30, func(gtx layout.Context) layout.Dimensions {
		return row(gtx, layout.Rigid(ic.layout(24, umber)), gap(14), layout.Rigid(t.pixel(38, umber, name)))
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

func (l *library) hero(gtx layout.Context, a *App, it *instanceItem) layout.Dimensions {
	t := a.theme
	size := hero
	if utf8.RuneCountInString(it.Name) > 22 {
		size = 54
	}
	return column(gtx,
		layout.Rigid(t.pixels(2, size, white, it.Name)),
		gap(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				fact(t, &iconCube, describe(it.Instance)), gap(22),
				fact(t, &iconJar, plural(it.mods, "mod")), gap(22),
				fact(t, &iconGlobe, plural(it.saves, "world")), gap(22),
				fact(t, &iconMemory, memory(it.MemoryMB)))
		}),
		gap(20),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.bigButton(gtx, &l.play, &iconPlay, "Play")
				}), gap(12),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.bigIconButton(gtx, &l.folder, &iconFolder, "Open folder")
				}), gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.bigIconButton(gtx, &l.trash, &iconTrash, "Move to trash")
				}), gap(16),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					// Names the button under the pointer.
					switch {
					case l.folder.Hovered():
						return t.pixel(label, white, "Open folder")(gtx)
					case l.trash.Hovered():
						return t.pixel(label, white, "Move to trash")(gtx)
					}
					return layout.Dimensions{}
				}))
		}),
	)
}

// fact is a small icon with a few words.
func fact(t *theme, ic *icon, s string) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return row(gtx, layout.Rigid(ic.layout(12, gold)), gap(8), layout.Rigid(t.lit(16, white, s)))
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

// hotbar draws the nine slots. The selected one gets a thick white frame.
func (l *library) hotbar(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	side, edge := gtx.Dp(76), gtx.Dp(px)
	bar := side*len(l.slots) + 2*edge
	total := image.Pt(bar+gtx.Dp(12)+side, side+2*edge)
	fill(gtx, alpha(hollow, 0xd8), image.Rect(0, 0, bar, total.Y))

	var selected image.Point
	hovered, hoveredAt := "", image.Point{}
	for i := range l.slots {
		c, it := &l.slots[i], l.find(a.settings.Hotbar[i])
		at := image.Pt(edge+i*side, edge)
		name := "Empty slot " + strconv.Itoa(i+1)
		if it != nil {
			name = it.Name
			if it.ID == l.selected {
				selected = at
			}
		}
		if c.Hovered() {
			hovered, hoveredAt = name, at
			if it == nil {
				hovered = "New instance"
			} else if it.ID == l.selected {
				hovered = "" // its name is already the headline
			}
		}
		off := op.Offset(at).Push(gtx.Ops)
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(side, side))
		c.layout(gtx, name, func(gtx layout.Context) layout.Dimensions {
			box := image.Rectangle{Max: image.Pt(side, side)}
			sunken(gtx, box.Max, c.Hovered())
			in := box.Inset(2 * edge)
			if it != nil {
				o := op.Offset(in.Min).Push(gtx.Ops)
				if p := a.thumb(it.world, true); p != nil {
					coverAt(gtx, p.img, in.Size(), landmark, 1, f32.Point{})
				}
				o.Pop()
			} else if c.Hovered() {
				n := gtx.Dp(24)
				o := op.Offset(image.Pt((side-n)/2, (side-n)/2)).Push(gtx.Ops)
				iconPlus.layout(24, gold)(gtx)
				o.Pop()
			}
			fg := white
			if it == nil {
				fg = alpha(mist, 0x60)
			}
			o := op.Offset(in.Min.Add(image.Pt(gtx.Dp(4), -gtx.Dp(1)))).Push(gtx.Ops)
			gtx.Constraints.Min = image.Point{}
			t.pixel(label, fg, strconv.Itoa(i+1))(gtx)
			o.Pop()
			return layout.Dimensions{Size: box.Max}
		})
		off.Pop()
	}
	if l.current() != nil && a.slotOf(l.selected) >= 0 {
		selected.X = int(l.marker.to(gtx, float32(selected.X), 26))
		box := image.Rectangle{Max: image.Pt(side, side)}.Add(selected)
		frame(gtx, hollow, box.Inset(-4*edge), edge)
		frame(gtx, white, box.Inset(-3*edge), 3*edge)
	}
	// Beside the hotbar, a chest opens the rest.
	off := op.Offset(image.Pt(bar+gtx.Dp(12), edge)).Push(gtx.Ops)
	chest := gtx
	chest.Constraints = layout.Exact(image.Pt(side, side))
	l.all.block(chest, "All instances", stone, 0, 0, iconChest.layout(36, white))
	off.Pop()
	if l.all.Hovered() {
		hovered, hoveredAt = "All instances (E)", image.Pt(bar+gtx.Dp(12), edge)
	}
	if hovered != "" {
		t.tooltip(gtx, hovered, hoveredAt.X+side/2, 0, total.X)
	}
	return layout.Dimensions{Size: total}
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

// layoutAll draws the Instances page. Pressing a number while pointing at an
// instance moves it to that hotbar slot, as in the game's inventory.
func (l *library) layoutAll(gtx layout.Context, a *App) layout.Dimensions {
	k := pressed(gtx, append(digits, "E")...)
	if k == "E" {
		a.goTo(pagePlay)
		gtx.Execute(op.InvalidateCmd{})
	}
	for _, it := range l.items {
		if it.click.Clicked(gtx) {
			l.selected = it.ID
			a.goTo(pagePlay)
			gtx.Execute(op.InvalidateCmd{})
		}
		if k != "" && k != "E" && (it.click.Hovered() || gtx.Focused(&it.click.Clickable)) {
			a.assign(it.ID, int(k[0]-'1'))
			k = ""
		}
	}
	if l.create.Clicked(gtx) {
		openCreate(a)
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	t := a.theme
	return layout.Inset{Top: 14, Left: 32, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.header(gtx, "Instances", layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &l.create, gold, &iconPlus, "New instance")
				}), gap(12))
			}),
			gap(4),
			layout.Rigid(t.text(body, regular, mist, "Point at an instance and press 1 to 9 to put it in that hotbar slot.")),
			gap(18),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if len(l.items) == 0 {
					return t.message(gtx, "No instances yet", "Make one and it will show up here and in your hotbar.", nil)
				}
				return t.grid(gtx, &l.list, len(l.items), 230, func(gtx layout.Context, i int) layout.Dimensions {
					return l.card(gtx, a, l.items[i])
				})
			}),
		)
	})
}

func (l *library) card(gtx layout.Context, a *App, it *instanceItem) layout.Dimensions {
	t := a.theme
	size := image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.X*10/16)
	return it.click.layout(gtx, it.Name, func(gtx layout.Context) layout.Dimensions {
		if p := a.thumb(it.world, true); p != nil {
			cover(gtx, p.img, size)
		} else {
			fill(gtx, pebble, image.Rectangle{Max: size})
		}
		all := image.Rectangle{Max: size}
		fade(gtx, hollow, all, image.Pt(0, size.Y*9/10), image.Pt(0, size.Y/3))
		edge := hollow
		if it.click.Hovered() {
			edge = white
		} else if it.ID == l.selected {
			edge = gold
		}
		frame(gtx, edge, all, gtx.Dp(px))
		if n := a.slotOf(it.ID); n >= 0 {
			o := op.Offset(image.Pt(gtx.Dp(8), gtx.Dp(8))).Push(gtx.Ops)
			box := image.Pt(gtx.Dp(26), gtx.Dp(28))
			bevel(gtx, obsidian, box, false)
			gtx := gtx
			gtx.Constraints = layout.Exact(box)
			layout.Center.Layout(gtx, t.pixel(label, white, strconv.Itoa(n+1)))
			o.Pop()
		}
		gtx.Constraints = layout.Exact(size)
		layout.SW.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return pad(10, 12, func(gtx layout.Context) layout.Dimensions {
				return column(gtx,
					layout.Rigid(t.pixel(heading, white, it.Name)),
					layout.Rigid(t.lit(small, white, describe(it.Instance))))
			})(gtx)
		})
		return layout.Dimensions{Size: size}
	})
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
