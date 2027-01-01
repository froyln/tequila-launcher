package ui

import (
	"cmp"
	"context"
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/curseforge"
	"github.com/froyln/tequila-launcher/internal/ftb"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/modrinth"
	"github.com/froyln/tequila-launcher/internal/mods"
	"github.com/froyln/tequila-launcher/internal/mojang"
)

const pageSize = 30

// discover searches the sites with mods and modpacks, and shows the versions
// of the chosen project.
type discover struct {
	fresh  int // cards that came into view in this frame
	opened bool
	stale  bool // something outside the page changed what it should show
	query  widget.Editor
	site   int    // index into the sources
	kind   choice // index into the site's kinds
	list   widget.List
	retry  clickable

	filters                      bool // whether the column with them is open
	filterList                   widget.List
	version, loader              string
	wanted                       []string // category IDs
	order                        content.Sort
	toggle, sortBy               clickable
	siteMenu, kindMenu           clickable
	fits, versionMenu, loaderFor clickable
	reset                        clickable
	games                        []string // Minecraft releases
	groups                       map[string][]content.Category
	groupClicks                  map[string]*clickable

	hits    []*projectItem
	total   int
	err     error
	loading bool
	cancel  context.CancelFunc

	project        *projectItem
	versions       []content.Version
	versionsErr    error
	versionsBusy   bool
	versionsCancel context.CancelFunc
	versionList    widget.List
	page, close    clickable
	versionsRetry  clickable

	target string            // the instance to install into, if the user chose one
	have   map[string]string // versions it has, by site and project
	get    clickable
	gets   map[string]*clickable // by version
}

type projectItem struct {
	content.Project
	click  clickable
	drawn  int          // the last frame that had its text
	shaper *text.Shaper // and what shaped it, which a new font replaces
}

// freshCards is how many cards may come into view in one frame. The shapes of all
// their letters have to be made, and a whole window of them at once would be a
// frame one can see, and leave buffers of that size behind.
const freshCards = 12

var kindNames = map[content.Kind]string{
	content.Mod: "Mods", content.Modpack: "Modpacks", content.ResourcePack: "Resource packs",
	content.Shader: "Shaders", content.DataPack: "Data packs",
}

var sortNames = []string{"Best match", "Most downloaded", "Most popular", "Recently updated", "Newest"}

func (a *App) sources() []content.Source {
	if a.sites != nil {
		return a.sites
	}
	return []content.Source{modrinth.Client{}, curseforge.Client{Key: cmp.Or(a.settings.CurseForgeKey, curseforge.BuildKey)}, ftb.Client{}}
}

func (d *discover) source(a *App) content.Source { return a.sources()[d.site] }

func (d *discover) kindNow(a *App) content.Kind {
	kinds := d.source(a).Kinds()
	return kinds[min(d.kind.index, len(kinds)-1)]
}

// locked reports whether the site cannot be used yet.
func (d *discover) locked(a *App) bool {
	c, ok := d.source(a).(curseforge.Client)
	return ok && c.Key == ""
}

// usesLoader reports whether a kind of project is made for a mod loader.
func usesLoader(k content.Kind) bool { return k == content.Mod || k == content.Modpack }

// restart shows the results for changed filters.
func (d *discover) restart(a *App) {
	d.hits, d.project = nil, nil
	d.search(a, false, 0)
	d.loadCategories(a)
}

// search starts a new search, or loads the next page when more is set. A
// search already running is abandoned.
func (d *discover) search(a *App, more bool, delay time.Duration) {
	if d.cancel != nil {
		d.cancel()
	}
	if d.locked(a) {
		d.loading, d.err = false, nil
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel, d.loading, d.err = cancel, true, nil
	src := d.source(a)
	q := content.Query{Text: strings.TrimSpace(d.query.Text()), Kind: d.kindNow(a), Limit: pageSize,
		GameVersion: d.version, Categories: slices.Clone(d.wanted), Sort: d.order}
	if usesLoader(q.Kind) {
		q.Loader = d.loader
	}
	if more {
		q.Offset = len(d.hits)
	}
	a.async(func() func() {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil
		}
		r, err := src.Search(ctx, q)
		items := make([]*projectItem, len(r.Hits))
		for i, p := range r.Hits {
			items[i] = &projectItem{Project: p}
		}
		return func() {
			if ctx.Err() != nil {
				return // a newer search has replaced this one
			}
			d.loading, d.err = false, err
			if err != nil {
				return
			}
			d.total = r.Total
			if more {
				d.hits = append(d.hits, items...)
				if len(items) == 0 {
					d.total = len(d.hits)
				}
				return
			}
			d.hits = items
			d.list.Position = layout.Position{}
		}
	})
}

func (d *discover) show(a *App, p *projectItem) {
	if d.versionsCancel != nil {
		d.versionsCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.versionsCancel = cancel
	d.project, d.versions, d.versionsErr, d.versionsBusy = p, nil, nil, true
	d.versionList.Position = layout.Position{}
	src, version, loader := d.source(a), d.version, ""
	switch kind := d.kindNow(a); {
	case usesLoader(kind):
		loader = d.loader
	case kind == content.DataPack:
		loader = string(kind) // or a project that is a mod as well shows those versions
	}
	a.async(func() func() {
		v, err := src.Versions(ctx, p.ID, version, loader)
		return func() {
			if ctx.Err() == nil {
				d.versions, d.versionsErr, d.versionsBusy = v, err, false
			}
		}
	})
}

// shelf names the categories of the current site and kind.
func (d *discover) shelf(a *App) string { return d.source(a).Name() + " " + string(d.kindNow(a)) }

// loadCategories fetches them once per site and kind.
func (d *discover) loadCategories(a *App) {
	name, src, kind := d.shelf(a), d.source(a), d.kindNow(a)
	if _, ok := d.groups[name]; ok || !src.Filters() || d.locked(a) {
		return
	}
	if d.groups == nil {
		d.groups, d.groupClicks = map[string][]content.Category{}, map[string]*clickable{}
	}
	d.groups[name] = nil
	a.async(func() func() {
		list, err := src.Categories(context.Background(), kind)
		return func() {
			if err != nil {
				delete(d.groups, name) // tried again with the next search
				return
			}
			d.groups[name] = list
		}
	})
}

func (d *discover) open(a *App) {
	d.opened = true
	d.query.SingleLine = true
	for i, s := range a.sources() {
		if s.Name() == a.settings.Source {
			d.site = i
		}
	}
	a.gameVersions(func(m mojang.Manifest, err error) {
		if err != nil {
			return // the ones known from before will do
		}
		d.games = d.games[:0]
		for _, v := range m.Versions {
			if v.Type == mojang.Release {
				d.games = append(d.games, v.ID)
			}
		}
	})
	d.restart(a)
}

func (d *discover) update(gtx layout.Context, a *App) {
	if !d.opened {
		d.open(a)
	}
	if d.stale {
		d.stale = false
		d.restart(a)
	}
	before := d.kindNow(a)
	if d.siteMenu.Clicked(gtx) {
		var names []string
		for _, s := range a.sources() {
			names = append(names, s.Name())
		}
		a.pickFrom(names, d.site, func(i int) {
			if i == d.site {
				return
			}
			d.site = i
			// Stay with the same kind of project if the new site has it.
			d.kind.index = max(slices.Index(d.source(a).Kinds(), before), 0)
			d.wanted = nil
			d.restart(a)
		})
	}
	kinds := d.source(a).Kinds()
	setKind := func(i int) {
		d.kind.index, d.wanted = i, nil
		d.restart(a)
	}
	if d.kind.update(gtx, len(kinds)) {
		setKind(d.kind.index)
	}
	if d.kindMenu.Clicked(gtx) {
		a.pickFrom(d.kindNames(a), d.kind.index, setKind)
	}
	if changed(gtx, &d.query) {
		d.search(a, false, 250*time.Millisecond) // wait for a pause in typing
	}
	if d.toggle.Clicked(gtx) {
		d.filters = !d.filters
	}
	if d.sortBy.Clicked(gtx) {
		a.pickFrom(lang.All(sortNames...), int(d.order), func(i int) {
			d.order = content.Sort(i)
			d.restart(a)
		})
	}
	d.updateFilters(gtx, a)
	if d.retry.Clicked(gtx) {
		d.search(a, len(d.hits) > 0, 0)
	}
	for _, p := range d.hits {
		if p.click.Clicked(gtx) {
			d.show(a, p)
		}
	}
	if d.project != nil {
		if d.get.Clicked(gtx) {
			switch j := a.jobs[d.jobKey(a)]; {
			case j == nil:
				d.installInto(a, nil)
			case j.pack != "":
				a.stopPack(j)
			default:
				j.cancel()
			}
		}
		for i := range d.versions {
			if d.getVersion(d.versions[i].ID).Clicked(gtx) {
				d.installInto(a, &d.versions[i])
			}
		}
		if d.page.Clicked(gtx) && d.project.Page != "" {
			a.open(d.project.Page)
		}
		if d.versionsRetry.Clicked(gtx) {
			d.show(a, d.project)
		}
		if d.close.Clicked(gtx) {
			d.project = nil
		}
	}
}

func (d *discover) updateFilters(gtx layout.Context, a *App) {
	if d.fits.Clicked(gtx) {
		items := slices.Clone(a.library.items) // it can change while the menu is open
		names := make([]string, len(items))
		for i, it := range items {
			names[i] = it.Name
		}
		if len(names) == 0 {
			a.say(lang.T("You have no instances yet."))
		} else {
			a.pickFrom(names, -1, func(i int) {
				d.fit(a, items[i])
				d.restart(a)
			})
		}
	}
	if d.versionMenu.Clicked(gtx) {
		d.pickVersion(a)
	}
	if d.loaderFor.Clicked(gtx) {
		ids, names := []string{""}, []string{lang.T("Any loader")}
		for _, l := range core.Loaders {
			if l != core.Vanilla && l == l.ModsFor() {
				ids, names = append(ids, string(l)), append(names, l.String())
			}
		}
		a.pickFrom(names, slices.Index(ids, d.loader), func(i int) {
			d.loader = ids[i]
			d.restart(a)
		})
	}
	for _, c := range d.groups[d.shelf(a)] {
		if d.categoryClick(c).Clicked(gtx) {
			if i := slices.Index(d.wanted, c.ID); i >= 0 {
				d.wanted = slices.Delete(slices.Clone(d.wanted), i, i+1)
			} else {
				d.wanted = append(slices.Clone(d.wanted), c.ID)
			}
			d.restart(a)
		}
	}
	if d.reset.Clicked(gtx) {
		d.version, d.loader, d.wanted = "", "", nil
		d.restart(a)
	}
}

// pickVersion opens a menu with the versions of Minecraft that the chosen
// loader is made for.
func (d *discover) pickVersion(a *App) {
	loader := core.Vanilla
	if d.loader != "" && usesLoader(d.kindNow(a)) {
		loader = core.Loader(d.loader)
	}
	chosen := d.loader
	a.gamesFor(loader, func(has func(string) bool, err error) {
		if a.page != pageDiscover || a.modal != nil || d.loader != chosen {
			return // the user has gone on
		}
		games := slices.Clone(d.games)
		if err == nil { // or else all of them are better than none
			games = slices.DeleteFunc(games, func(g string) bool { return !has(g) })
		}
		a.pickFrom(append([]string{lang.T("Any version")}, games...), slices.Index(games, d.version)+1, func(i int) {
			d.version = ""
			if i > 0 {
				d.version = games[i-1]
			}
			d.restart(a)
		})
	})
}

// fit sets the filters to what an instance can use, and makes it the one to
// install into.
func (d *discover) fit(a *App, it *instanceItem) {
	d.version, d.loader, d.target = it.GameVersion, "", it.ID
	if it.Loader != core.Vanilla {
		d.loader = string(it.Loader.ModsFor())
	}
	d.recall(a)
}

// find opens the page to look for something, by name if that is known. Without
// an instance it need not fit any.
func (d *discover) find(a *App, it *instanceItem, kind content.Kind, name string) {
	if !d.opened {
		d.open(a)
	}
	if !slices.Contains(d.source(a).Kinds(), kind) {
		d.site = 0
	}
	d.kind.index, d.wanted = slices.Index(d.source(a).Kinds(), kind), nil
	d.query.SetText(name)
	if it != nil {
		d.fit(a, it)
	}
	d.restart(a)
	a.goTo(pageDiscover)
}

// chosen is the instance that the user is looking for something for. The
// filters can be changed later, and then it is no longer clear.
func (d *discover) chosen(a *App) *instanceItem {
	if it := a.library.instance(d.target); it != nil && it.GameVersion == d.version {
		return it
	}
	return nil
}

// recall reads again what the chosen instance has.
func (d *discover) recall(a *App) {
	id := d.target
	if id == "" {
		return
	}
	a.async(func() func() {
		list, _ := mods.List(a.dir, id) // the page of the instance tells about errors
		return func() {
			if d.target != id {
				return
			}
			d.have = map[string]string{}
			for _, i := range list {
				d.have[haveKey(i.Kind, i.Site, i.Project)] = i.Version
			}
		}
	})
}

// haveKey tells data packs from mods, as a project can be both.
func haveKey(k content.Kind, site, project string) string {
	if k == content.DataPack {
		project += " " + string(k)
	}
	return site + " " + project
}

// installed returns which version of a project the chosen instance has. Of a
// data pack it may have several, one for each world.
func (d *discover) installed(a *App, p *projectItem) string {
	if d.chosen(a) == nil {
		return ""
	}
	return d.have[haveKey(d.kindNow(a), d.source(a).Name(), p.ID)]
}

func (d *discover) installable(a *App) bool {
	return d.kindNow(a) == content.Modpack || slices.Contains(mods.Kinds, d.kindNow(a))
}

// installInto asks for an instance if none is chosen, and installs a version of
// the project, or the best one.
func (d *discover) installInto(a *App, v *content.Version) {
	src, p, kind := d.source(a), d.project.Project, d.kindNow(a)
	if kind == content.Modpack {
		if v == nil {
			best := mods.Best(d.versions)
			v = &best
		}
		a.installPack(src, p, *v)
		return
	}
	into := func(it *instanceItem, world string) {
		a.install(it, src, jobKey(it.ID, src.Name(), p.ID), []mods.Want{{Kind: kind, World: world, Project: p, Version: v}}, nil)
	}
	do := func(it *instanceItem) {
		if kind == content.DataPack {
			a.pickWorld(it, func(world string) { into(it, world) })
			return
		}
		into(it, "")
	}
	if it := d.chosen(a); it != nil && (v == nil || mods.Fits(*v, kind, it.Instance)) {
		do(it)
		return
	}
	var fit []*instanceItem
	var names []string
	for _, it := range a.library.items {
		if kind == content.Mod && it.Loader == core.Vanilla || v != nil && !mods.Fits(*v, kind, it.Instance) {
			continue
		}
		fit, names = append(fit, it), append(names, it.Name)
	}
	if len(fit) == 0 {
		a.say(lang.T("None of your instances can use this. Its versions show what it is made for."))
		return
	}
	a.pickFrom(names, -1, func(i int) {
		d.target, d.have = fit[i].ID, nil
		d.recall(a)
		do(fit[i])
	})
}

// pickWorld asks for a world of an instance, if there is more than one.
func (a *App) pickWorld(it *instanceItem, do func(folder string)) {
	a.async(func() func() {
		worlds, err := mods.Worlds(a.dir, it.ID)
		return func() {
			switch {
			case err != nil:
				a.fail(sentence(err))
			case len(worlds) == 0:
				a.say(lang.T("%s has no worlds yet. Data packs belong to one, so create it in the game first.", it.Name))
			case len(worlds) == 1:
				do(worlds[0].Folder)
			default:
				names := make([]string, len(worlds))
				for i, w := range worlds {
					names[i] = w.Name
					if slices.ContainsFunc(worlds, func(o mods.World) bool { return o.Name == w.Name && o.Folder != w.Folder }) {
						names[i] += " (" + w.Folder + ")"
					}
				}
				a.pickFrom(names, -1, func(i int) { do(worlds[i].Folder) })
			}
		}
	})
}

// jobKey is what the installation of the selected project is known by.
func (d *discover) jobKey(a *App) string {
	if d.kindNow(a) == content.Modpack {
		return packKey(d.source(a).Name(), d.project.ID)
	}
	return jobKey(d.target, d.source(a).Name(), d.project.ID)
}

// installButton is the main thing to do with a project.
func (d *discover) installButton(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	if text, busy := a.progress(gtx, d.jobKey(a), lang.T("Cancel")); busy {
		return t.button(gtx, &d.get, stone, &iconClose, text)
	}
	if d.kindNow(a) == content.Modpack && len(d.versions) == 0 {
		return t.button(gtx.Disabled(), &d.get, stone, &iconGet, lang.T("Install")) // until they are there
	}
	if d.kindNow(a) != content.DataPack && d.installed(a, d.project) != "" {
		return t.button(gtx.Disabled(), &d.get, stone, &iconCheck, lang.T("Installed"))
	}
	return t.button(gtx, &d.get, gold, &iconGet, lang.T("Install"))
}

func (d *discover) categoryClick(c content.Category) *clickable {
	id := c.Group + " " + c.ID
	if d.groupClicks[id] == nil {
		d.groupClicks[id] = new(clickable)
	}
	return d.groupClicks[id]
}

func (d *discover) kindNames(a *App) []string {
	var names []string
	for _, k := range d.source(a).Kinds() {
		names = append(names, lang.T(kindNames[k]))
	}
	return names
}

func (d *discover) layout(gtx layout.Context, a *App) layout.Dimensions {
	d.update(gtx, a)
	filters := d.source(a).Filters() && !d.locked(a)
	children := []layout.FlexChild{
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 12, Left: 24, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				wide := gtx.Constraints.Max.X >= gtx.Dp(740)
				return column(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return d.kinds(gtx, a, wide) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return d.bar(gtx, a, wide) }),
					gap(14),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if d.locked(a) {
							return d.unlock(gtx, a)
						}
						if !filters || !d.filters || !wide {
							return d.results(gtx, a)
						}
						return layout.Flex{}.Layout(gtx,
							layout.Rigid(width(200, func(gtx layout.Context) layout.Dimensions { return d.filterColumn(gtx, a) })),
							gap(16),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return d.results(gtx, a) }))
					}),
				)
			})
		}),
	}
	if d.project != nil {
		children = append(children, layout.Rigid(width(340, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
			return layout.Inset{Top: 12, Right: 20, Bottom: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return panel(gtx, func(gtx layout.Context) layout.Dimensions { return d.details(gtx, a) })
			})
		})))
	}
	return layout.Flex{}.Layout(gtx, children...)
}

// kinds chooses the kind of project, if the site has several. Without room they
// go into the bar.
func (d *discover) kinds(gtx layout.Context, a *App, wide bool) layout.Dimensions {
	names := d.kindNames(a)
	if !wide || len(names) == 1 || d.locked(a) {
		return layout.Dimensions{}
	}
	return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = 0
		return d.kind.layout(gtx, a.theme, names...)
	})
}

// bar is all about the search: where, for what, and in which order.
func (d *discover) bar(gtx layout.Context, a *App, wide bool) layout.Dimensions {
	t, names := a.theme, d.kindNames(a)
	menu := func(c *clickable, name, value string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.menuButton(gtx, c, name, value) })
	}
	children := []layout.FlexChild{menu(&d.siteMenu, lang.T("Site"), d.source(a).Name()), gap(8)}
	if d.locked(a) {
		return row(gtx, children...)
	}
	if !wide && len(names) > 1 {
		children = append(children, menu(&d.kindMenu, lang.T("Show"), names[d.kind.index]), gap(8))
	}
	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return t.input(gtx, &d.query, &iconSearch, lang.T("Search %s", d.source(a).Name()))
	}))
	if d.source(a).Filters() {
		if wide {
			name, face := lang.T("Filters"), pebble
			if n := d.narrowed(); n > 0 {
				name += " (" + strconv.Itoa(n) + ")"
			}
			if d.filters {
				face = stone
			}
			children = append(children, gap(8), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.button(gtx, &d.toggle, face, nil, name)
			}))
		}
		children = append(children, gap(8), menu(&d.sortBy, lang.T("Sort"), lang.T(sortNames[d.order])))
	}
	return row(gtx, append(children, gap(12))...)
}

// narrowed counts the filters in use.
func (d *discover) narrowed() int {
	n := len(d.wanted)
	if d.version != "" {
		n++
	}
	if d.loader != "" {
		n++
	}
	return n
}

// menuButton opens a menu and shows what is chosen in it.
func (t *theme) menuButton(gtx layout.Context, c *clickable, name, value string) layout.Dimensions {
	full := gtx.Constraints.Min.X == gtx.Constraints.Max.X
	title := name + ": " + value
	if name == lang.T("Sort") {
		value = title // or it would not be clear what the word means
	}
	return c.block(gtx, title, pebble, 8, 14, func(gtx layout.Context) layout.Dimensions {
		grow := layout.Rigid(t.strong(label, white, value))
		if full {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			grow = layout.Flexed(1, t.strong(label, white, value))
		}
		return row(gtx, grow, gap(10), layout.Rigid(iconOpen.layout(18, mist)))
	})
}

// unlock explains what CurseForge needs.
func (d *discover) unlock(gtx layout.Context, a *App) layout.Dimensions {
	if a.prefs.updateKey(gtx, a) {
		a.saveSettings()
	}
	return a.theme.message(gtx, lang.T("CurseForge needs a key"),
		lang.T("It only answers programs that send a key. You get one for free by signing in on its page for developers. It stays on this computer."),
		func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return a.prefs.keyField(gtx, a.theme)
		})
}

func (d *discover) filterColumn(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	var rows []layout.Widget
	menu := func(c *clickable, name, value string) {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: 10, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return column(gtx, layout.Rigid(t.text(small, medium, white, name)), gap(3),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return t.menuButton(gtx, c, name, value)
					}))
			})
		})
	}
	or := func(s, none string) string {
		if s == "" {
			return none
		}
		return s
	}
	menu(&d.fits, lang.T("Fit one of my instances"), lang.T("Choose"))
	menu(&d.versionMenu, "Minecraft", or(d.version, lang.T("Any version")))
	if usesLoader(d.kindNow(a)) {
		name := lang.T("Any loader")
		if d.loader != "" {
			name = core.Loader(d.loader).String()
		}
		menu(&d.loaderFor, lang.T("Mod loader"), name)
	}
	if d.narrowed() > 0 {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: 10, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return t.button(gtx, &d.reset, pebble, &iconClose, lang.T("Clear filters"))
			})
		})
	}
	group := ""
	for i, c := range d.groups[d.shelf(a)] {
		if c.Group != group || i == 0 {
			group = c.Group
			name := lang.T(or(group, "Categories"))
			rows = append(rows, pad(4, 0, t.strong(15, white, name)))
		}
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = 0
			return t.checkbox(gtx, d.categoryClick(c), slices.Contains(d.wanted, c.ID), lang.T(c.Name))
		})
	}
	return t.list(gtx, &d.filterList, len(rows), func(gtx layout.Context, i int) layout.Dimensions { return rows[i](gtx) })
}

func (d *discover) results(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	retry := func(gtx layout.Context) layout.Dimensions {
		return t.button(gtx, &d.retry, stone, nil, lang.T("Try again"))
	}
	if len(d.hits) == 0 {
		switch {
		case d.err != nil:
			return t.message(gtx, lang.T("The search did not work"), d.err.Error(), retry)
		case d.loading:
			return t.message(gtx, lang.T("Searching %s", d.source(a).Name()), lang.T("This usually takes a moment."), nil)
		}
		return t.message(gtx, lang.T("Nothing found"), lang.T("Check the spelling, or use fewer words and filters."), nil)
	}
	children := []layout.FlexChild{
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			d.fresh = 0
			dims := t.grid(gtx, &d.list, len(d.hits), 290, func(gtx layout.Context, i int) layout.Dimensions {
				return d.card(gtx, a, d.hits[i])
			})
			if !d.list.Position.BeforeEnd && len(d.hits) < d.total && !d.loading && d.err == nil {
				d.search(a, true, 0)
			}
			return dims
		}),
	}
	if d.err != nil {
		children = append(children, layout.Rigid(pad(10, 0, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Flexed(1, t.lines(2, body, regular, blush, d.err.Error())), gap(12), layout.Rigid(retry), gap(12))
		})))
	}
	return column(gtx, children...)
}

var (
	bannerPixels = image.Pt(400, 200)
	iconPixels   = image.Pt(96, 96)
)

// banner draws the project's own picture.
func (d *discover) banner(gtx layout.Context, a *App, p *projectItem, size image.Point) {
	c := rgb(p.Color)
	if p.Color == 0 {
		c = pebble
	}
	fill(gtx, shift(c, -0.45), image.Rectangle{Max: size})
	if pic := a.remote(p.Banner, bannerPixels); pic != nil {
		pic.draw(gtx, clip.RRect{Rect: image.Rectangle{Max: size}}, 0.5)
	}
}

func (d *discover) icon(gtx layout.Context, a *App, p *projectItem, side int) layout.Dimensions {
	return projectIcon(gtx, a, p.Icon, p.Color, side)
}

// projectIcon draws the icon of a project, or its colour until it is there.
func projectIcon(gtx layout.Context, a *App, address string, c uint32, side int) layout.Dimensions {
	size := image.Pt(side, side)
	box := image.Rectangle{Max: size}
	if pic := a.remote(address, iconPixels); pic != nil {
		pic.draw(gtx, round(gtx, box), 0.5)
	} else {
		face := pebble
		if c != 0 {
			face = rgb(c)
		}
		sheet(gtx, face, box)
	}
	return layout.Dimensions{Size: size}
}

// card shows a project with its icon. Its picture waits for the details, as
// thirty of them at once are too much to look at.
func (d *discover) card(gtx layout.Context, a *App, p *projectItem) layout.Dimensions {
	t := a.theme
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(104))
	return p.click.layout(gtx, p.Title, func(gtx layout.Context) layout.Dimensions {
		all := image.Rectangle{Max: size}
		face := obsidian
		if p == d.project || p.click.Hovered() {
			face = pebble
		}
		sheet(gtx, face, all)
		if p.drawn < a.web.frame-1 || p.shaper != t.shaper {
			if d.fresh == freshCards {
				again(gtx)
				return layout.Dimensions{Size: size}
			}
			d.fresh++
		}
		p.drawn, p.shaper = a.web.frame, t.shaper
		gtx.Constraints = layout.Exact(size)
		pad(14, 14, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return d.icon(gtx, a, p, gtx.Dp(52)) }),
				gap(14),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.Y = 0
					return column(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return row(gtx, layout.Flexed(1, t.strong(16, white, p.Title)), gap(8),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if d.installed(a, p) != "" {
										return iconCheck.layout(18, gold)(gtx)
									}
									return t.text(small, regular, mist, count(p.Downloads))(gtx)
								}))
						}),
						gap(3),
						layout.Rigid(t.lines(2, 14, regular, mist, p.Description)))
				}))
		})(gtx)
		if p == d.project {
			frame(gtx, gold, all)
		}
		return layout.Dimensions{Size: size}
	})
}

func (d *discover) details(gtx layout.Context, a *App) layout.Dimensions {
	t, p := a.theme, d.project
	return column(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if p.Banner == "" {
				return layout.Spacer{Height: 18}.Layout(gtx)
			}
			size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(132))
			d.banner(gtx, a, p, size)
			fade(gtx, obsidian, image.Rectangle{Max: size}, image.Pt(0, size.Y), image.Pt(0, size.Y/2))
			gtx.Constraints = layout.Exact(size)
			layout.NE.Layout(gtx, pad(10, 10, func(gtx layout.Context) layout.Dimensions {
				m := op.Record(gtx.Ops)
				button := t.iconButtonAt(gtx, &d.close, &iconClose, lang.T("Close details"), layout.SE)
				call := m.Stop()
				backing(gtx, image.Rectangle{Max: button.Size})
				call.Add(gtx.Ops)
				return button
			}))
			return layout.Dimensions{Size: size}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 18, Right: 14, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return column(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return row(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return d.icon(gtx, a, p, gtx.Dp(56)) }),
							gap(12),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return column(gtx,
									layout.Rigid(t.strongs(text.Start, 2, heading, white, p.Title)),
									layout.Rigid(t.text(small, regular, mist, credit(p.Author))))
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if p.Banner != "" {
									return layout.Dimensions{} // it is on the picture
								}
								return t.iconButtonAt(gtx, &d.close, &iconClose, lang.T("Close details"), layout.SE)
							}))
					}),
					gap(10),
					layout.Rigid(t.lines(4, body, regular, mist, p.Description)),
					gap(14),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = 0
						var children []layout.FlexChild
						if d.installable(a) {
							children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return d.installButton(gtx, a) }), gap(8))
						}
						if p.Page != "" {
							children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return t.button(gtx, &d.page, stone, nil, lang.T("View page"))
							}))
						}
						return row(gtx, children...)
					}),
					gap(16),
					layout.Rigid(t.strong(17, white, lang.T("Versions"))),
					gap(4),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return d.versionRows(gtx, a) }),
				)
			})
		}),
	)
}

func (d *discover) getVersion(id string) *clickable {
	if d.gets == nil {
		d.gets = map[string]*clickable{}
	}
	if d.gets[id] == nil {
		d.gets[id] = new(clickable)
	}
	return d.gets[id]
}

func (d *discover) versionRows(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	switch {
	case d.versionsBusy:
		return t.text(body, regular, mist, lang.T("Loading versions"))(gtx)
	case d.versionsErr != nil:
		return column(gtx,
			layout.Rigid(t.lines(0, body, regular, blush, d.versionsErr.Error())), gap(10),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = 0
				return t.button(gtx, &d.versionsRetry, stone, nil, lang.T("Try again"))
			}))
	case len(d.versions) == 0:
		if d.version != "" || d.loader != "" {
			return t.lines(0, body, regular, mist, lang.T("No version fits your filters. Clear them to see all."))(gtx)
		}
		return t.lines(0, body, regular, mist, lang.T("This project has not published any versions."))(gtx)
	}
	return t.list(gtx, &d.versionList, len(d.versions), func(gtx layout.Context, i int) layout.Dimensions {
		v := d.versions[i]
		return pad(6, 0, func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return column(gtx,
						layout.Rigid(t.text(body, medium, white, v.Name)),
						layout.Rigid(t.text(small, regular, mist, support(v))),
						layout.Rigid(t.text(small, regular, mist, release(v))))
				}), gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					switch {
					case !d.installable(a):
						return layout.Dimensions{}
					case d.kindNow(a) != content.DataPack && d.installed(a, d.project) == v.ID:
						return pad(9, 9, iconCheck.layout(18, gold))(gtx)
					}
					return t.iconButton(gtx, d.getVersion(v.ID), &iconGet, lang.T("Install %s", v.Name))
				}), gap(12))
		})(gtx)
	})
}

// support describes what a version runs on, such as "Fabric, Quilt for 1.21 to 1.21.4".
func support(v content.Version) string {
	var loaders []string
	for _, l := range v.Loaders {
		if slices.Contains(core.Loaders, core.Loader(l)) {
			loaders = append(loaders, core.Loader(l).String())
		}
	}
	// Snapshots do not sort with releases, so they only count when alone.
	list := slices.DeleteFunc(slices.Clone(v.GameVersions), func(g string) bool { return !content.IsRelease(g) })
	if len(list) == 0 {
		list = v.GameVersions
	} else {
		slices.SortFunc(list, content.CompareGames)
	}
	games := lang.T("any version")
	switch n := len(list); {
	case n == 1:
		games = list[0]
	case n > 1:
		games = lang.T("%s to %s", list[0], list[n-1])
	}
	if len(loaders) == 0 {
		return "Minecraft " + games
	}
	return lang.T("%s for %s", strings.Join(loaders, ", "), games)
}

func release(v content.Version) string {
	s := lang.Date(v.Published.Local(), "2 Jan 2006")
	if v.File.Size > 0 {
		s += ", " + megabytes(v.File.Size)
	}
	if v.Channel != "release" && v.Channel != "" {
		s += ", " + v.Channel
	}
	return s
}

func credit(author string) string {
	if author == "" {
		return ""
	}
	return lang.T("by %s", author)
}

func count(n int) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}
