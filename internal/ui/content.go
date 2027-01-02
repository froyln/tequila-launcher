package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// contents is the page with what is installed in one instance.
type contents struct {
	id     string // instance
	items  []mods.Item
	loaded bool
	err    error
	turn   int    // of the last reload
	kind   choice // index into mods.Kinds
	search widget.Editor
	list   widget.List
	rows   map[string]*contentRow
	finds  map[string]*clickable // by the name of a mod that is missing

	back, add, folder, check, all, get clickable
	every, none, turnOn, turnOff       clickable // for the selected ones
	high                               int       // of the line with the search, which they stand in for

	missing  []mods.Missing // from the modpack
	problems []mods.Problem

	pack                 *mods.PackInfo // nil if it has none
	versions             []content.Version
	versionsErr          error
	packUpdate, packPick clickable

	checking bool
	updates  map[string][]mods.Want // by site
}

type contentRow struct {
	on, pick, page, update, remove clickable
	picked                         bool
}

// instance returns the one with an ID, or nil if it is gone.
func (l *library) instance(id string) *instanceItem {
	if i := slices.IndexFunc(l.items, func(it *instanceItem) bool { return it.ID == id }); i >= 0 {
		return l.items[i]
	}
	return nil
}

// openContents shows what an instance has.
func (a *App) openContents(it *instanceItem) {
	a.contents = contents{id: it.ID, rows: map[string]*contentRow{}, finds: map[string]*clickable{}}
	a.contents.reload(a)
	a.goTo(pageContents)
}

func (c *contents) reload(a *App) {
	id, last := c.id, a.turn(&c.turn)
	if it := a.library.instance(id); it != nil {
		in := it.Instance
		a.async(func() func() { // apart from the list, as it reads all files the first time
			problems, _ := mods.Check(context.Background(), a.dir, in) // the list tells what cannot be read
			return func() {
				if last() {
					c.problems = problems
				}
			}
		})
	}
	a.async(func() func() {
		list, err := mods.List(a.dir, id)
		missing, pack := mods.StillMissing(a.dir, id), mods.PackOf(a.dir, id)
		return func() {
			if last() {
				first := c.pack == nil && pack != nil
				c.items, c.err, c.loaded, c.missing, c.pack = list, err, true, missing, pack
				if first {
					c.readVersions(a)
				}
			}
		}
	})
}

// packSite returns where the modpack comes from, or nil if the site cannot be
// used, such as CurseForge without a key.
func (c *contents) packSite(a *App) content.Source {
	all := a.sources()
	if i := slices.IndexFunc(all, func(s content.Source) bool { return s.Name() == c.pack.Site }); i >= 0 {
		return all[i]
	}
	return nil
}

// readVersions finds out whether there is a newer version of the modpack.
func (c *contents) readVersions(a *App) {
	id, project, src := c.id, c.pack.Project.ID, c.packSite(a)
	if src == nil {
		return
	}
	a.async(func() func() {
		list, err := src.Versions(context.Background(), project, "", "")
		return func() {
			if c.id == id {
				c.versions, c.versionsErr = list, err
			}
		}
	})
}

// change does something to the files of an instance that is not running.
func (a *App) change(it *instanceItem, do func() error) {
	if a.active(it.ID) != nil {
		a.say(lang.T("%s is in use. Stop it first.", it.Name))
		return
	}
	if a.occupied(&it.Instance) {
		return
	}
	a.async(func() func() {
		err := do()
		return func() {
			if err != nil {
				a.fail(sentence(err))
			}
			a.contents.reload(a)
			a.discover.recall(a)
			a.library.reload(a)
		}
	})
}

// install gets projects into an instance. The key is what the interface knows
// the job by.
func (a *App) install(it *instanceItem, src content.Source, key string, wants []mods.Want, done func()) {
	a.installWith(it, src, key, wants, nil, done)
}

// installWith is install with files that the user has downloaded, by SHA-1.
func (a *App) installWith(it *instanceItem, src content.Source, key string, wants []mods.Want, local map[string]string, done func()) {
	if a.jobs[key] != nil {
		return
	}
	if a.active(it.ID) != nil {
		a.say(lang.T("%s is in use. Stop it first.", it.Name))
		return
	}
	in := it.Instance
	ctx, j := a.begin(key, "")
	j.Local = local
	a.async(func() func() {
		defer j.cancel()
		added, err := a.getMods(ctx, a.dir, src, in, wants, &j.Job)
		return func() {
			delete(a.jobs, key)
			a.contents.reload(a)
			a.discover.recall(a)
			a.library.reload(a)
			var page *mods.WebOnly
			switch {
			case errors.Is(err, context.Canceled):
			case errors.As(err, &page):
				a.fetch(page, local, func(local map[string]string) { a.installWith(it, src, key, wants, local, done) })
			case err != nil:
				a.fail(sentence(err))
			default:
				var names []string
				for _, i := range added {
					names = append(names, i.Name())
				}
				where := in.Name
				if n := len(added); n > 0 && added[0].World != "" && added[0].World == added[n-1].World {
					where = added[0].WorldName
				}
				a.say(lang.T("Installed %s in %s.", listed(names), where))
				if done != nil {
					done()
				}
			}
		}
	})
}

// job is an installation under way.
type job struct {
	mods.Job
	cancel  context.CancelFunc
	pack    string // name of the modpack, if it is one
	copies  bool   // it is an import from another launcher
	exports bool   // it makes a modpack from an instance
	does    string // what it does with a world
	silent  bool   // the user has not asked for it
}

func (j *job) verb() string {
	switch {
	case j.copies:
		return lang.T("Importing")
	case j.does != "":
		return j.does
	case j.exports:
		return lang.T("Exporting")
	}
	return lang.T("Installing")
}

func (a *App) begin(key, pack string) (context.Context, *job) {
	ctx, cancel := context.WithCancel(context.Background())
	if a.jobs == nil {
		a.jobs = map[string]*job{}
	}
	a.jobs[key] = &job{cancel: cancel, pack: pack}
	return ctx, a.jobs[key]
}

// packKey starts with a space, which no folder of an instance does.
func packKey(site, project string) string { return " pack " + site + " " + project }

// installPack makes an instance from a modpack.
func (a *App) installPack(src content.Source, p content.Project, v content.Version) {
	mb := a.settings.MemoryMB
	a.makePack(packKey(src.Name(), p.ID), p.Title, nil, func(ctx context.Context, j *mods.Job) (core.Instance, []mods.Missing, error) {
		return a.getPack(ctx, a.dir, src, p, v, mb, j)
	})
}

// makePack runs the installation of a modpack and tells how it ended. The map
// has files that the user has downloaded, by SHA-1.
func (a *App) makePack(key, title string, local map[string]string, do func(context.Context, *mods.Job) (core.Instance, []mods.Missing, error)) {
	if a.jobs[key] != nil {
		return
	}
	ctx, j := a.begin(key, title)
	j.Local = local
	a.async(func() func() {
		defer j.cancel()
		in, missing, err := do(ctx, &j.Job)
		return func() {
			delete(a.jobs, key)
			var page *mods.WebOnly
			switch {
			case errors.Is(err, context.Canceled):
				return
			case errors.As(err, &page):
				a.fetch(page, local, func(local map[string]string) { a.makePack(key, title, local, do) })
				return
			case err != nil:
				a.fail(sentence(err))
				return
			}
			a.library.reload(a)
			a.library.selected = in.ID
			if len(missing) > 0 {
				a.showMissing(in, missing)
				return
			}
			a.say(lang.T("%s is ready. It is with your instances.", in.Name))
		}
	})
}

// occupied tells the user when an instance is being changed or copied, as
// nothing else should happen to it then.
func (a *App) occupied(it *core.Instance) bool {
	for key := range a.jobs {
		if strings.HasPrefix(key, it.ID+" ") {
			a.say(lang.T("Tequila is still working on %s. Wait until it is done.", it.Name))
			return true
		}
	}
	return false
}

// changePack moves an instance to another version of its modpack, after a
// question.
func (a *App) changePack(it *instanceItem, src content.Source, v content.Version) {
	if a.active(it.ID) != nil {
		a.say(lang.T("%s is in use. Stop it first.", it.Name))
		return
	}
	if a.occupied(&it.Instance) {
		return
	}
	detail := lang.T("Files that you changed, removed or turned off stay that way, and so do your worlds.")
	if !slices.Contains(v.GameVersions, it.GameVersion) && len(v.GameVersions) > 0 {
		detail = lang.T("It is for Minecraft %s. A world cannot go back to an older Minecraft, so back up yours first, under Worlds. %s", v.GameVersions[len(v.GameVersions)-1], detail)
	}
	a.offer(lang.T("Change to %s?", v.Name), detail, lang.T("Not now"), nil, lang.T("Change"), func() { a.movePackWith(it, src, v, nil) })
}

// movePackWith changes the version with files that the user has downloaded, by
// SHA-1.
func (a *App) movePackWith(it *instanceItem, src content.Source, v content.Version, local map[string]string) {
	key := jobKey(it.ID, src.Name(), "modpack")
	if a.jobs[key] != nil || a.active(it.ID) != nil {
		return
	}
	id, name := it.ID, it.Name
	ctx, j := a.begin(key, name)
	j.Local = local
	a.async(func() func() {
		defer j.cancel()
		report, err := a.movePack(ctx, a.dir, src, id, v, &j.Job)
		return func() {
			delete(a.jobs, key)
			a.library.reload(a)
			if a.contents.id == id {
				a.contents.updates = nil
				a.contents.reload(a)
			}
			a.discover.recall(a)
			var page *mods.WebOnly
			switch {
			case errors.Is(err, context.Canceled):
			case errors.As(err, &page):
				a.fetch(page, local, func(local map[string]string) { a.movePackWith(it, src, v, local) })
			case err != nil:
				a.fail(sentence(err))
			case len(report.Beside) > 0:
				a.offer(lang.T("%s now has %s", name, v.Name), lang.T("You and the modpack both changed %s. Yours stay in use. Those of the modpack are beside them, and their names end in .pack-new.", lang.Plural(len(report.Beside), "file")),
					lang.T("Done"), nil, lang.T("Open folder"), func() { a.open(a.dir.GameDir(id)) })
			case len(report.Missing) > 0:
				a.showMissing(it.Instance, report.Missing)
			default:
				a.say(lang.T("%s now has %s.", name, v.Name))
			}
		}
	})
}

// stopPack asks before the work of minutes is thrown away.
func (a *App) stopPack(j *job) {
	if j.exports {
		a.ask(lang.T("Stop exporting %s?", j.pack), lang.T("The unfinished file is removed. The instance stays as it is."), lang.T("Keep going"), lang.T("Stop"), j.cancel)
		return
	}
	if j.copies {
		a.ask(lang.T("Stop importing %s?", j.pack), lang.T("Instances that are done stay. The originals are not touched."), lang.T("Keep going"), lang.T("Stop"), j.cancel)
		return
	}
	a.ask(lang.T("Stop installing %s?", j.pack), lang.T("What has been downloaded for it is thrown away."), lang.T("Keep going"), lang.T("Stop"), j.cancel)
}

// installing returns the installation of a modpack that is under way, if any.
func (a *App) installing() *job {
	var first *job
	for _, j := range a.jobs {
		if j.pack != "" && (first == nil || j.pack < first.pack) {
			first = j
		}
	}
	return first
}

// listed joins names for a sentence, and only counts them when there are many.
func listed(names []string) string {
	switch n := len(names); {
	case n == 0:
		return lang.T("nothing new")
	case n == 1:
		return names[0]
	case n > 4:
		return lang.T("%s and %s more", names[0], fmt.Sprint(n-1))
	default:
		return lang.T("%s and %s", strings.Join(names[:n-1], ", "), names[n-1])
	}
}

func jobKey(instance, site, project string) string { return instance + " " + site + " " + project }

// itemKey is what the update of an item is known by.
func (c *contents) itemKey(it mods.Item) string {
	return strings.TrimSpace(jobKey(c.id, it.Site, it.Project+" "+it.World))
}

// progress names a job that is under way, and keeps the window up to date.
func (a *App) progress(gtx layout.Context, key, verb string) (string, bool) {
	j := a.jobs[key]
	if j == nil {
		return "", false
	}
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(pollEvery)})
	return fmt.Sprintf("%s, %d%%", verb, int(j.Part()*100)), true
}

func (c *contents) kindNow() content.Kind { return mods.Kinds[c.kind.index] }

// newer returns the update for an item, if one was found.
func (c *contents) newer(it mods.Item) *mods.Want {
	for i, w := range c.updates[it.Site] {
		if w.For(it) {
			return &c.updates[it.Site][i]
		}
	}
	return nil
}

// updated forgets the update of an item, or all of a site. By then the page
// may show another instance.
func (c *contents) updated(instance, site string, it *mods.Item) {
	if c.id != instance || c.updates == nil {
		return
	}
	c.updates[site] = slices.DeleteFunc(c.updates[site], func(w mods.Want) bool { return it == nil || w.For(*it) })
}

// updatable reports whether anything came from a site, or may be known to one.
func (c *contents) updatable() bool {
	return slices.ContainsFunc(c.items, func(i mods.Item) bool { return i.Project != "" && !i.Pack || i.ByHand() })
}

func concerns(p mods.Problem, it mods.Item) bool {
	return p.Item.Kind == it.Kind && p.Item.File == it.File && p.Item.Off == it.Off
}

// find is the button to get a mod that is missing.
func (c *contents) find(p mods.Problem) *clickable {
	if c.finds[p.Missing] == nil {
		c.finds[p.Missing] = new(clickable)
	}
	return c.finds[p.Missing]
}

// problem tells what is wrong, and offers to look for what is missing.
func (c *contents) problem(gtx layout.Context, t *theme, p mods.Problem) layout.Dimensions {
	text := t.lines(0, small, regular, blush, p.Text)
	if p.Missing == "" {
		return text(gtx)
	}
	return layout.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return row(gtx, layout.Flexed(1, text), gap(10), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, c.find(p), stone, &iconSearch, lang.T("Find %s", p.Missing))
		}))
	})
}

func (c *contents) shown() (list []mods.Item) {
	text := strings.ToLower(strings.TrimSpace(c.search.Text()))
	for _, it := range c.items {
		if it.Kind == c.kindNow() && strings.Contains(strings.ToLower(it.Name()+"\n"+it.WorldName), text) {
			list = append(list, it)
		}
	}
	// What needs a look comes first.
	wrong := func(it mods.Item) int {
		if slices.ContainsFunc(c.problems, func(p mods.Problem) bool { return concerns(p, it) }) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(list, func(x, y mods.Item) int { return wrong(x) - wrong(y) })
	return list
}

func (c *contents) row(it mods.Item) *contentRow {
	name := string(it.Kind) + " " + it.World + "/" + it.File
	if c.rows[name] == nil {
		c.rows[name] = new(contentRow)
	}
	return c.rows[name]
}

// picked returns what is selected.
func (c *contents) picked() (list []mods.Item) {
	for _, it := range c.shown() {
		if c.row(it).picked {
			list = append(list, it)
		}
	}
	return list
}

func (c *contents) unpick() {
	for _, r := range c.rows {
		r.picked = false
	}
}

// wants returns the updates from a site for what is selected, or for
// everything if nothing is. What was removed since then does not come back.
func (c *contents) wants(site string, picked []mods.Item) (list []mods.Want) {
	if len(picked) == 0 {
		picked = c.items
	}
	for _, w := range c.updates[site] {
		if slices.ContainsFunc(picked, func(i mods.Item) bool { return i.Site == site && w.For(i) }) {
			list = append(list, w)
		}
	}
	return list
}

// turnAll switches items on or off. It asks first if others that stay on need
// them.
func (c *contents) turnAll(a *App, it *instanceItem, list []mods.Item, on bool) {
	do := func() {
		a.change(it, func() (err error) {
			for _, m := range list { // one that fails does not stop the others
				err = cmp.Or(err, mods.Turn(a.dir, it.ID, m, on))
			}
			return err
		})
	}
	var off, by, worlds []string
	for _, m := range list {
		if on || m.Off {
			continue
		}
		off = append(off, m.Name())
		rest := slices.DeleteFunc(slices.Clone(c.items), func(o mods.Item) bool {
			return slices.ContainsFunc(list, func(l mods.Item) bool { return c.row(l) == c.row(o) })
		})
		needed := m.NeededBy(rest)
		for _, name := range needed {
			if !slices.Contains(by, name) {
				by = append(by, name)
			}
		}
		if len(needed) > 0 && m.World != "" && !slices.Contains(worlds, m.WorldName) {
			worlds = append(worlds, m.WorldName)
		}
	}
	if len(by) == 0 {
		do()
		return
	}
	effect := lang.T("The game will probably not start")
	if len(worlds) > 0 {
		effect = lang.T("%s may not work", listed(worlds))
	}
	detail, keep := lang.T("%s, as %s cannot do without it.", effect, listed(by)), lang.T("Keep it on")
	if len(off) > 1 {
		detail, keep = lang.T("%s, as %s cannot do without them.", effect, listed(by)), lang.T("Keep them on")
	}
	a.offer(lang.T("Turn off %s?", listed(off)), detail, keep, nil, lang.T("Turn off"), do)
}

func (c *contents) lookForUpdates(a *App, it *instanceItem) {
	c.checking = true
	id, in, sources := c.id, it.Instance, a.sources()
	a.async(func() func() {
		items, unknown := mods.Recognize(context.Background(), a.dir, sources, in)
		found, err := mods.Updates(context.Background(), a.dir, sources, in, items)
		err = cmp.Or(unknown, err)
		return func() {
			if c.id != id {
				return
			}
			c.checking, c.updates = false, found
			c.reload(a) // files added by hand may have a name now
			n := 0
			for _, list := range found {
				n += len(list)
			}
			switch {
			case err != nil:
				a.fail(lang.T("Not everything could be checked. %s", sentence(err)))
			case n == 0:
				a.say(lang.T("Everything is up to date."))
			}
		}
	})
}

func (c *contents) update(gtx layout.Context, a *App, it *instanceItem) {
	picked := c.picked()
	escape := pressed(gtx, key.NameEscape) != ""
	if c.none.Clicked(gtx) || escape && len(picked) > 0 {
		c.unpick()
		picked, escape = nil, false
	}
	if c.back.Clicked(gtx) || escape {
		a.goTo(pageLibrary)
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	if c.kind.update(gtx, len(mods.Kinds)) || changed(gtx, &c.search) {
		c.list.Position = layout.Position{}
	}
	if c.folder.Clicked(gtx) {
		a.open(a.dir.GameDir(it.ID))
	}
	if c.get.Clicked(gtx) {
		a.showMissing(it.Instance, c.missing)
	}
	if c.pack != nil {
		src := c.packSite(a)
		if c.packUpdate.Clicked(gtx) && src != nil {
			if j := a.jobs[jobKey(it.ID, c.pack.Site, "modpack")]; j != nil {
				a.stopPack(j)
			} else if v := c.pack.Better(c.versions, it.GameVersion); v != nil {
				a.changePack(it, src, *v)
			}
		}
		if c.packPick.Clicked(gtx) && src != nil {
			list := c.versions // it can change while the menu is open
			names := make([]string, len(list))
			for i, v := range list {
				names[i] = v.Name
			}
			now := slices.IndexFunc(list, func(v content.Version) bool { return v.ID == c.pack.Version.ID })
			a.pickFrom(names, now, func(i int) {
				if i != now {
					a.changePack(it, src, list[i])
				}
			})
		}
	}
	if c.add.Clicked(gtx) {
		a.discover.find(a, it, c.kindNow(), "")
		return
	}
	for _, p := range c.problems {
		if p.Missing != "" && c.find(p).Clicked(gtx) {
			if p.Page != "" {
				a.open(p.Page)
				continue
			}
			a.discover.find(a, it, content.Mod, p.Missing)
			return
		}
	}
	if c.check.Clicked(gtx) && !c.checking {
		c.lookForUpdates(a, it)
	}
	if c.all.Clicked(gtx) {
		for _, src := range a.sources() {
			if wants := c.wants(src.Name(), picked); len(wants) > 0 {
				a.install(it, src, jobKey(it.ID, src.Name(), "updates"), wants, func() {
					if len(picked) == 0 {
						c.updated(it.ID, src.Name(), nil)
					}
					for _, m := range picked {
						if m.Site == src.Name() {
							c.updated(it.ID, m.Site, &m)
						}
					}
				})
			}
		}
	}
	if c.turnOn.Clicked(gtx) {
		c.turnAll(a, it, picked, true)
	}
	if c.turnOff.Clicked(gtx) {
		c.turnAll(a, it, picked, false)
	}
	if c.every.Clicked(gtx) || chord(gtx, "A") {
		for _, m := range c.shown() {
			c.row(m).picked = true
		}
	}
	for _, m := range c.shown() {
		r := c.row(m)
		if r.on.Clicked(gtx) {
			c.turnAll(a, it, []mods.Item{m}, m.Off)
		}
		if r.pick.Clicked(gtx) {
			r.picked = !r.picked
		}
		if r.page.Clicked(gtx) && m.Page != "" {
			a.open(m.Page)
		}
		if r.update.Clicked(gtx) {
			if w := c.newer(m); w != nil {
				src := a.sources()[slices.IndexFunc(a.sources(), func(s content.Source) bool { return s.Name() == m.Site })]
				a.install(it, src, c.itemKey(m), []mods.Want{*w}, func() { c.updated(it.ID, m.Site, &m) })
			}
		}
		if r.remove.Clicked(gtx) {
			detail := lang.T("You can put it back from the trash, which is in Settings under Files.")
			if m.World != "" {
				detail = lang.T("What it has already done to %s stays. %s", m.WorldName, detail)
			} else if by := m.NeededBy(c.items); len(by) > 0 {
				detail = lang.T("The game will probably not start, as %s cannot do without it.", listed(by))
			}
			a.ask(lang.T("Move %s to the trash?", m.Name()), detail, lang.T("Keep it"), lang.T("Move to trash"), func() {
				a.change(it, func() error { return mods.Remove(a.dir, it.ID, m) })
			})
		}
	}
}

func (c *contents) layout(gtx layout.Context, a *App) layout.Dimensions {
	t, it := a.theme, a.library.instance(c.id)
	if it == nil { // removed in the meantime
		a.goTo(pageLibrary)
		gtx.Execute(op.InvalidateCmd{})
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	c.search.SingleLine = true
	c.update(gtx, a, it)
	names := make([]string, len(mods.Kinds))
	for i, k := range mods.Kinds {
		n := 0
		for _, m := range c.items {
			if m.Kind == k {
				n++
			}
		}
		names[i] = lang.T(kindNames[k])
		if n > 0 {
			names[i] += fmt.Sprintf(" (%d)", n)
		}
	}
	what := lang.Lower(lang.T(kindNames[c.kindNow()]))
	button := func(cl *clickable, face int, ic *icon, name string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if face == 0 {
				return t.button(gtx, cl, gold, ic, name)
			}
			return t.button(gtx, cl, stone, ic, name)
		})
	}
	return layout.Inset{Top: 12, Left: 24, Right: 24}.Layout(gtx, width(1000, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return row(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.iconButtonAt(gtx, &c.back, &iconBack, lang.T("Back to instances"), layout.SW)
					}), gap(14),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return column(gtx, layout.Rigid(t.strong(heading, white, it.Name)), layout.Rigid(t.text(small, medium, mist, describe(it.Instance))))
					}), gap(12),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(c.missing) == 0 {
							return layout.Dimensions{}
						}
						return layout.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return t.button(gtx, &c.get, stone, &iconGet, lang.T("%s missing", lang.Plural(len(c.missing), "file")))
						})
					}),
					button(&c.folder, 1, &iconFolder, lang.T("Open folder")), gap(8),
					button(&c.add, 0, &iconPlus, lang.T("Add %s", what)))
			}), gap(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if c.pack == nil {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return c.packLine(gtx, a, it) })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var lines []layout.FlexChild
				for _, p := range c.problems {
					if p.Item.File == "" {
						lines = append(lines, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.problem(gtx, t, p) }))
					}
				}
				if len(lines) == 0 {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return flat(gtx, obsidian) },
						pad(9, 12, func(gtx layout.Context) layout.Dimensions { return column(gtx, lines...) }))
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if picked := c.picked(); len(picked) > 0 {
					gtx.Constraints.Min.Y = c.high // so that the list stays where it is
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return c.pickedBar(gtx, a, it, picked) })
				}
				d := row(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.kind.layout(gtx, t, names...) }), gap(8),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return t.input(gtx, &c.search, &iconSearch, lang.T("Search %s", what))
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(c.shown()) < 2 {
							return layout.Dimensions{}
						}
						return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return t.iconButtonAt(gtx, &c.every, &iconAll, lang.T("Select all"), layout.SE)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if c.updatable() {
							return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return c.updateButton(gtx, a, it, nil) })
						}
						return layout.Dimensions{}
					}))
				c.high = d.Size.Y
				return d
			}), gap(12),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				list := c.shown()
				switch {
				case !c.loaded:
					return layout.Dimensions{Size: gtx.Constraints.Max}
				case c.err != nil:
					return t.message(gtx, lang.T("The mods cannot be listed"), sentence(c.err), nil)
				case len(list) == 0 && c.search.Len() > 0:
					return t.message(gtx, lang.T("Nothing found"), lang.T("No %s with that name are installed.", what), nil)
				case len(list) == 0 && c.kindNow() == content.Mod && it.Loader == core.Vanilla:
					return t.message(gtx, lang.T("Mods need a mod loader"), lang.T("Edit %s and choose one, such as Fabric. Resource packs work without one.", it.Name), nil)
				case len(list) == 0 && c.kindNow() == content.DataPack:
					return t.message(gtx, lang.T("No data packs yet"), lang.T("Each belongs to one world. Add some from Discover, and choose the world there."), nil)
				case len(list) == 0:
					return t.message(gtx, lang.T("No %s yet", what), lang.T("Add some from Discover, or put files into the folder."), nil)
				}
				return t.list(gtx, &c.list, len(list), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Inset{Bottom: 6, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return c.line(gtx, a, list[i]) })
				})
			}))
	}))
}

// packLine names the modpack and offers its other versions.
func (c *contents) packLine(gtx layout.Context, a *App, it *instanceItem) layout.Dimensions {
	t, better := a.theme, c.pack.Better(c.versions, it.GameVersion)
	detail := lang.T("Up to date")
	switch {
	case c.packSite(a) == nil:
		detail = lang.T("%s is not set up, so its versions cannot be read", c.pack.Site)
	case c.versionsErr != nil:
		detail = lang.T("Its versions could not be read")
	case c.versions == nil:
		detail = lang.T("Looking for updates")
	case better != nil:
		detail = lang.T("%s is out", better.Name)
	}
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return flat(gtx, obsidian) }, pad(9, 12, func(gtx layout.Context) layout.Dimensions {
		text, busy := a.progress(gtx, jobKey(it.ID, c.pack.Site, "modpack"), lang.T("Cancel"))
		return row(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return column(gtx, layout.Rigid(t.strong(label, white, c.pack.Project.Title+", "+c.pack.Version.Name)), layout.Rigid(t.text(small, regular, mist, detail)))
			}), gap(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if busy || len(c.versions) < 2 {
					return layout.Dimensions{}
				}
				return t.button(gtx, &c.packPick, stone, nil, lang.T("Other versions"))
			}), gap(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				switch {
				case busy:
					return t.button(gtx, &c.packUpdate, stone, &iconClose, text)
				case better != nil:
					return t.button(gtx, &c.packUpdate, gold, nil, lang.T("Update modpack"))
				}
				return layout.Dimensions{}
			}))
	}))
}

// pickedBar stands in for the search while something is selected, and has what
// can be done with all of it.
func (c *contents) pickedBar(gtx layout.Context, a *App, it *instanceItem, picked []mods.Item) layout.Dimensions {
	t := a.theme
	turn := func(cl *clickable, off bool, name string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !slices.ContainsFunc(picked, func(m mods.Item) bool { return m.Off == off }) {
				gtx = gtx.Disabled()
			}
			return t.button(gtx, cl, stone, nil, name)
		})
	}
	return row(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.iconButtonAt(gtx, &c.none, &iconClose, lang.T("Select nothing"), layout.SW)
		}), gap(12),
		layout.Flexed(1, t.strong(label, white, lang.T("%s selected", fmt.Sprint(len(picked))))), gap(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if len(picked) == len(c.shown()) {
				return layout.Dimensions{}
			}
			return layout.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return t.iconButtonAt(gtx, &c.every, &iconAll, lang.T("Select all"), layout.SE)
			})
		}),
		turn(&c.turnOn, true, lang.T("Turn on")), gap(8),
		turn(&c.turnOff, false, lang.T("Turn off")),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !c.updatable() {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return c.updateButton(gtx, a, it, picked) })
		}))
}

// updateButton updates what is selected, or everything if nothing is.
func (c *contents) updateButton(gtx layout.Context, a *App, it *instanceItem, picked []mods.Item) layout.Dimensions {
	t, n, known := a.theme, 0, 0
	for site, list := range c.updates {
		if text, busy := a.progress(gtx, jobKey(it.ID, site, "updates"), lang.T("Updating")); busy {
			return t.button(gtx.Disabled(), &c.all, stone, nil, text)
		}
		known += len(list)
		n += len(c.wants(site, picked))
	}
	switch {
	case c.checking:
		return t.button(gtx.Disabled(), &c.check, stone, nil, lang.T("Checking"))
	case n > 0 && len(picked) > 0:
		return t.button(gtx, &c.all, gold, nil, lang.T("Update (%s)", fmt.Sprint(n)))
	case known > 0 && len(picked) > 0: // but only for others
		return t.button(gtx.Disabled(), &c.all, stone, nil, lang.T("Update"))
	case n > 0:
		return t.button(gtx, &c.all, gold, nil, lang.T("Update all (%s)", fmt.Sprint(n)))
	}
	return t.button(gtx, &c.check, stone, nil, lang.T("Look for updates"))
}

// line is one installed thing: whether it is on, what it is, and what can be
// done with it.
func (c *contents) line(gtx layout.Context, a *App, m mods.Item) layout.Dimensions {
	t, r := a.theme, c.row(m)
	fg := white
	if m.Off {
		fg = mist
	}
	detail := m.VersionName
	switch {
	case m.Project == "" && m.Pack:
		detail = lang.T("Part of the modpack")
	case m.Project == "":
		detail = lang.T("Added by you")
	}
	if m.World != "" {
		detail += lang.T(", in %s", m.WorldName)
	}
	if m.Off {
		detail += lang.T(", off")
	}
	about := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		r.pick.calm = true // the row gets a border
		return r.pick.layout(gtx, lang.T("Select %s", m.Name()), func(gtx layout.Context) layout.Dimensions {
			semantic.SelectedOp(r.picked).Add(gtx.Ops)
			gtx.Constraints.Min.X = gtx.Constraints.Max.X // all of the row, not only the words
			return row(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return projectIcon(gtx, a, m.Icon, m.Color, gtx.Dp(36))
				}), gap(12),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return column(gtx, layout.Rigid(t.strong(label, fg, m.Name())), layout.Rigid(t.text(small, regular, mist, detail)))
				}))
		})
	})}
	for _, p := range c.problems {
		if concerns(p, m) {
			about = append(about, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 48}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return c.problem(gtx, t, p) })
			}))
		}
	}
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		d := flat(gtx, obsidian)
		if r.picked {
			frame(gtx, gold, image.Rectangle{Max: d.Size})
		}
		return d
	}, pad(9, 12, func(gtx layout.Context) layout.Dimensions {
		return row(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.tick(gtx, &r.on, !m.Off, lang.T("Use %s", m.Name()))
			}), gap(10),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return column(gtx, about...)
			}), gap(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if text, busy := a.progress(gtx, c.itemKey(m), lang.T("Updating")); busy {
					return t.button(gtx.Disabled(), &r.update, stone, nil, text)
				}
				if c.newer(m) == nil {
					return layout.Dimensions{}
				}
				return t.button(gtx, &r.update, gold, nil, lang.T("Update"))
			}), gap(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if m.Page == "" {
					return layout.Dimensions{}
				}
				return t.button(gtx, &r.page, stone, nil, lang.T("Page"))
			}), gap(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.iconButton(gtx, &r.remove, &iconTrash, lang.T("Remove %s", m.Name()))
			}))
	}))
}
