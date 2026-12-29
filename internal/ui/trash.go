package ui

import (
	"cmp"
	"image"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/mods"
	"github.com/froyln/tequila-launcher/internal/scene"
)

// trash is the page with everything that was removed. It belongs to the
// settings.
type trash struct {
	items  []*trashItem
	loaded bool
	busy   bool // something is being put back or deleted
	list   widget.List
	search widget.Editor

	back, folder, empty clickable
}

type trashItem struct {
	core.Trashed
	name, kind string
	owner      string // ID of the instance it belongs to, if any
	world      string // its name, if it is one

	restore, purge clickable
}

func (p *trash) reload(a *App) {
	a.async(func() func() {
		list, err := a.dir.ListTrash()
		names := map[string]string{}
		all, _ := a.dir.ListInstances() // the library reports damaged ones
		for _, in := range all {
			names[in.ID] = in.Name
		}
		worlds := make([]string, len(list))
		for i, t := range list {
			if t.World() {
				w, _ := mods.ReadWorld(t.Path)
				worlds[i] = cmp.Or(w.Name, t.Name())
			}
		}
		return func() {
			if err != nil {
				a.fail("The trash could not be read. " + err.Error())
				return
			}
			old := map[string]*trashItem{}
			for _, it := range p.items {
				old[it.Path] = it
			}
			items := make([]*trashItem, len(list))
			for i, t := range list {
				it := old[t.Path] // or a click under way would be lost
				if it == nil {
					it = new(trashItem)
				}
				it.Trashed, it.world = t, worlds[i]
				it.describe(names)
				items[i] = it
			}
			p.items, p.loaded = items, true
		}
	})
}

// describe says what it is. The names are those of the instances there are.
func (it *trashItem) describe(names map[string]string) {
	it.name, it.kind = it.Name(), "File"
	id, inside := it.Owner()
	it.owner = id
	folder, _, _ := strings.Cut(it.From, "/")
	switch {
	case it.Instance != nil:
		it.name, it.kind = it.Instance.Name, describe(*it.Instance)
	case it.world != "":
		it.name, it.kind = it.world, "World"
	case strings.HasPrefix(inside, "backups/"):
		it.kind = "Backup"
	case folder == "skins":
		it.name, it.kind = skinName(it.name), "Skin"
	case strings.HasPrefix(inside, "screenshots/"):
		it.kind = "Screenshot"
	case strings.HasPrefix(inside, "mods/"):
		it.kind = "Mod"
	case strings.HasPrefix(inside, "resourcepacks/"):
		it.kind = "Resource pack"
	case strings.HasPrefix(inside, "shaderpacks/"):
		it.kind = "Shader pack"
	case strings.HasPrefix(inside, "saves/") && strings.Contains(inside, "/datapacks/"):
		it.kind = "Data pack"
	}
	if id != "" {
		name := names[id]
		if name == "" {
			name = "an instance that is gone"
		}
		it.kind += " of " + name
	}
}

func (p *trash) shown() (list []*trashItem) {
	text := strings.ToLower(strings.TrimSpace(p.search.Text()))
	for _, it := range p.items {
		if strings.Contains(strings.ToLower(it.name+"\n"+it.kind), text) {
			list = append(list, it)
		}
	}
	return list
}

func (p *trash) size() (bytes int64) {
	for _, it := range p.items {
		bytes += it.Bytes
	}
	return bytes
}

func (p *trash) update(gtx layout.Context, a *App) {
	if p.back.Clicked(gtx) || pressed(gtx, key.NameEscape) != "" {
		a.goTo(pageSettings)
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	if changed(gtx, &p.search) {
		p.list.Position = layout.Position{}
	}
	if p.folder.Clicked(gtx) {
		a.open(a.dir.Trash())
	}
	if p.empty.Clicked(gtx) && len(p.items) > 0 {
		all := p.items
		a.ask("Delete everything in the trash?", plural(len(all), "item")+", "+gigabytes(p.size())+". They are deleted for good, with all worlds in them. Nobody can get them back.",
			"Keep them", "Delete everything", func() { p.purge(a, all, "The trash is empty.") })
	}
	for _, it := range p.items {
		if it.restore.Clicked(gtx) {
			p.restore(a, it)
		}
		if it.purge.Clicked(gtx) {
			detail := "It is deleted for good, and nobody can get it back."
			if it.Instance != nil {
				detail = "Its worlds, mods and settings are deleted for good, and nobody can get them back."
			}
			a.ask("Delete "+it.name+"?", detail, "Keep it", "Delete for good", func() { p.purge(a, []*trashItem{it}, "Deleted "+it.name+".") })
		}
	}
}

func (p *trash) restore(a *App, it *trashItem) {
	if p.busy {
		return
	}
	if owner := a.library.instance(it.owner); owner != nil {
		if a.active(owner.ID) != nil {
			a.say(owner.Name + " is in use. Stop it first.")
			return
		}
		if a.occupied(&owner.Instance) {
			return
		}
	}
	p.busy = true
	a.async(func() func() {
		err := a.dir.Restore(it.Trashed)
		return func() {
			p.busy = false
			if err != nil {
				a.fail("Could not put " + it.name + " back. " + sentence(err))
			} else {
				a.say("Put " + it.name + " back.")
				a.library.reload(a)
			}
			p.reload(a)
		}
	})
}

// purge deletes items for good.
func (p *trash) purge(a *App, items []*trashItem, done string) {
	if p.busy {
		return
	}
	p.busy = true
	a.async(func() func() {
		var problem error
		for _, it := range items {
			if err := a.dir.Purge(it.Trashed); err != nil {
				problem = err
			}
		}
		a.dir.Collect() // mods that only these had
		return func() {
			p.busy = false
			if problem != nil {
				a.fail("Not everything could be deleted. " + sentence(problem))
			} else {
				a.say(done)
			}
			p.reload(a)
		}
	})
}

func (p *trash) layout(gtx layout.Context, a *App) layout.Dimensions {
	p.search.SingleLine = true
	p.update(gtx, a)
	t := a.theme
	return layout.Inset{Top: 12, Left: 24, Right: 24, Bottom: 16}.Layout(gtx, width(1000, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				about := "What you remove waits here until you delete it for good."
				if len(p.items) > 0 {
					about = plural(len(p.items), "item") + ", " + gigabytes(p.size()) + ". They stay until you delete them for good."
				}
				if p.busy {
					about = "Working on it."
				}
				return row(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.iconButton(gtx, &p.back, &iconBack, "Back to settings")
					}), gap(14),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return column(gtx, layout.Rigid(t.strong(heading, white, "Trash")), layout.Rigid(t.text(small, medium, mist, about)))
					}), gap(12),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.button(gtx, &p.folder, stone, &iconFolder, "Open folder")
					}), gap(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(p.items) == 0 || p.busy {
							gtx = gtx.Disabled()
						}
						return t.button(gtx, &p.empty, brick, &iconTrash, "Empty trash")
					}))
			}), gap(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(p.items) < 8 {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return t.input(gtx, &p.search, &iconSearch, "Search the trash")
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				list := p.shown()
				switch {
				case !p.loaded:
					return layout.Dimensions{Size: gtx.Constraints.Max}
				case len(p.items) == 0:
					return t.message(gtx, "The trash is empty", "Instances, mods, skins and screenshots that you remove come here first, so a wrong click costs nothing.", nil)
				case len(list) == 0:
					return t.message(gtx, "Nothing found", "Nothing in the trash has that name.", nil)
				}
				return t.list(gtx, &p.list, len(list), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Inset{Bottom: 6, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return p.line(gtx, a, list[i]) })
				})
			}))
	}))
}

func (p *trash) line(gtx layout.Context, a *App, it *trashItem) layout.Dimensions {
	t := a.theme
	if p.busy {
		gtx = gtx.Disabled()
	}
	detail := it.kind
	if !it.Deleted.IsZero() {
		detail += ", removed " + ago(it.Deleted, time.Now())
	}
	if it.From == "" {
		detail += ". Tequila does not know where it was"
	}
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return flat(gtx, obsidian) }, pad(8, 10, func(gtx layout.Context) layout.Dimensions {
		return row(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return it.picture(gtx, a) }), gap(12),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return column(gtx, layout.Rigid(t.strong(label, white, it.name)), layout.Rigid(t.text(small, regular, mist, detail)))
			}), gap(12),
			layout.Rigid(t.text(small, regular, mist, gigabytes(it.Bytes))), gap(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if it.From == "" {
					return layout.Dimensions{}
				}
				fg := white
				if p.busy {
					fg = mist
				}
				return it.restore.block(gtx, "Put back "+it.name, stone, 8, 16, t.strong(label, fg, "Put back"))
			}), gap(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.iconButton(gtx, &it.purge, &iconTrash, "Delete "+it.name+" for good")
			}))
	}))
}

// picture is the world of an instance, a screenshot, or else a symbol.
func (it *trashItem) picture(gtx layout.Context, a *App) layout.Dimensions {
	size := image.Pt(gtx.Dp(64), gtx.Dp(36))
	box := image.Rectangle{Max: size}
	defer rounded(gtx, box).Push(gtx.Ops).Pop()
	fill(gtx, pebble, box)
	symbol, focus := &iconLines, float32(0.5)
	var p *picture
	switch {
	case it.Instance != nil:
		w := worldOf(*it.Instance)
		symbol, p, focus = &iconCube, a.thumb(w, false), scene.Landmark(uint64(w.seed))
	case strings.HasPrefix(it.kind, "Screenshot"):
		symbol, p = &iconPicture, a.shot(it.Path, tileSide)
	case it.world != "":
		symbol, focus, p = &iconWorld, 0.5, a.worldIcon(it.Path)
	case it.kind == "Skin":
		symbol = &iconPlayer
	}
	if p != nil {
		coverAt(gtx, p.img, size, focus)
		return layout.Dimensions{Size: size}
	}
	gtx.Constraints = layout.Exact(size)
	return layout.Center.Layout(gtx, symbol.layout(18, mist))
}

// ago tells a day in the way people say it.
func ago(then, now time.Time) string {
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	switch then = then.In(now.Location()); {
	case !then.Before(today):
		return "today"
	case !then.Before(today.AddDate(0, 0, -1)):
		return "yesterday"
	}
	return "on " + then.Format("2 Jan 2006")
}
