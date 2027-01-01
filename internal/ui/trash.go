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
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/mods"
	"github.com/froyln/tequila-launcher/internal/scene"
)

// trash is the page with everything that was removed. It belongs to the
// settings.
type trash struct {
	items  []*trashItem
	loaded bool
	turn   int  // of the last reload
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
	last := a.turn(&p.turn)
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
			if !last() {
				return
			}
			if err != nil {
				a.fail(lang.T("The trash could not be read. %s", err.Error()))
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
	it.name, it.kind = it.Name(), lang.T("File")
	id, inside := it.Owner()
	it.owner = id
	folder, _, _ := strings.Cut(it.From, "/")
	switch {
	case it.Instance != nil:
		it.name, it.kind = it.Instance.Name, describe(*it.Instance)
	case it.world != "":
		it.name, it.kind = it.world, lang.T("World")
	case strings.HasPrefix(inside, "backups/"):
		it.kind = lang.T("Backup")
	case folder == "skins":
		it.name, it.kind = skinName(it.name), lang.T("Skin")
	case strings.HasPrefix(inside, "screenshots/"):
		it.kind = lang.T("Screenshot")
	case strings.HasPrefix(inside, "mods/"):
		it.kind = lang.T("Mod")
	case strings.HasPrefix(inside, "resourcepacks/"):
		it.kind = lang.T("Resource pack")
	case strings.HasPrefix(inside, "shaderpacks/"):
		it.kind = lang.T("Shader pack")
	case strings.HasPrefix(inside, "saves/") && strings.Contains(inside, "/datapacks/"):
		it.kind = lang.T("Data pack")
	}
	if id != "" {
		name := names[id]
		if name == "" {
			name = lang.T("an instance that is gone")
		}
		it.kind += lang.T(" of %s", name)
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
		a.ask(lang.T("Delete everything in the trash?"), lang.T("%s, %s. They are deleted for good, with all worlds in them. Nobody can get them back.", lang.Plural(len(all), "item"), gigabytes(p.size())),
			lang.T("Keep them"), lang.T("Delete everything"), func() { p.purge(a, all, lang.T("The trash is empty.")) })
	}
	for _, it := range p.items {
		if it.restore.Clicked(gtx) {
			p.restore(a, it)
		}
		if it.purge.Clicked(gtx) {
			detail := lang.T("It is deleted for good, and nobody can get it back.")
			if it.Instance != nil {
				detail = lang.T("Its worlds, mods and settings are deleted for good, and nobody can get them back.")
			}
			a.ask(lang.T("Delete %s?", it.name), detail, lang.T("Keep it"), lang.T("Delete for good"), func() { p.purge(a, []*trashItem{it}, lang.T("Deleted %s.", it.name)) })
		}
	}
}

func (p *trash) restore(a *App, it *trashItem) {
	if p.busy {
		return
	}
	if owner := a.library.instance(it.owner); owner != nil {
		if a.active(owner.ID) != nil {
			a.say(lang.T("%s is in use. Stop it first.", owner.Name))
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
				a.fail(lang.T("Could not put %s back. %s", it.name, sentence(err)))
			} else {
				a.say(lang.T("Put %s back.", it.name))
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
				a.fail(lang.T("Not everything could be deleted. %s", sentence(problem)))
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
				about := lang.T("What you remove waits here until you delete it for good.")
				if len(p.items) > 0 {
					about = lang.T("%s, %s. They stay until you delete them for good.", lang.Plural(len(p.items), "item"), gigabytes(p.size()))
				}
				if p.busy {
					about = lang.T("Working on it.")
				}
				return row(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.iconButtonAt(gtx, &p.back, &iconBack, lang.T("Back to settings"), layout.SW)
					}), gap(14),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return column(gtx, layout.Rigid(t.strong(heading, white, lang.T("Trash"))), layout.Rigid(t.text(small, medium, mist, about)))
					}), gap(12),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.button(gtx, &p.folder, stone, &iconFolder, lang.T("Open folder"))
					}), gap(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(p.items) == 0 || p.busy {
							gtx = gtx.Disabled()
						}
						return t.button(gtx, &p.empty, brick, &iconTrash, lang.T("Empty trash"))
					}))
			}), gap(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(p.items) < 8 {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return t.input(gtx, &p.search, &iconSearch, lang.T("Search the trash"))
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				list := p.shown()
				switch {
				case !p.loaded:
					return layout.Dimensions{Size: gtx.Constraints.Max}
				case len(p.items) == 0:
					return t.message(gtx, lang.T("The trash is empty"), lang.T("Instances, mods, skins and screenshots that you remove come here first, so a wrong click costs nothing."), nil)
				case len(list) == 0:
					return t.message(gtx, lang.T("Nothing found"), lang.T("Nothing in the trash has that name."), nil)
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
		detail += lang.T(", removed %s", ago(it.Deleted, time.Now()))
	}
	if it.From == "" {
		detail += lang.T(". Tequila does not know where it was")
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
				return it.restore.block(gtx, lang.T("Put back %s", it.name), stone, 8, 16, t.strong(label, fg, lang.T("Put back")))
			}), gap(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.iconButton(gtx, &it.purge, &iconTrash, lang.T("Delete %s for good", it.name))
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
	case strings.Contains(it.From, "/screenshots/"):
		symbol, p = &iconPicture, a.shot(it.Path, tileSide)
	case it.world != "":
		symbol, focus, p = &iconWorld, 0.5, a.worldIcon(it.Path)
	case strings.HasPrefix(it.From, "skins/"):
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
		return lang.T("today")
	case !then.Before(today.AddDate(0, 0, -1)):
		return lang.T("yesterday")
	}
	return lang.T("on %s", lang.Date(then, "2 Jan 2006"))
}
