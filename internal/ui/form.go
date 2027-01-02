package ui

import (
	"context"
	"fmt"
	"image"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/launch"
	"github.com/froyln/tequila-launcher/internal/mojang"
	"github.com/froyln/tequila-launcher/internal/scene"
)

// instanceForm is the page for making or editing an instance. The world being chosen
// fills the window behind it.
type instanceForm struct {
	app       *App
	old       *core.Instance // the one being edited, nil for a new one
	group     widget.Editor
	groups    []string // already in use, offered as buttons
	picks     []clickable
	memory    stepper
	mb        int
	name      widget.Editor
	filter    widget.Editor
	loader    core.Loader
	pickLoad  clickable
	number    string // the loader's own version, empty for the best one
	pickNum   clickable
	asking    bool // for the loader's versions
	scenes    []clickable
	scene     int
	seed      uint32
	shuffle   clickable
	own       clickable
	fromPack  clickable
	picture   string // the user's own, instead of a world
	mine      string // the one they had or picked last, which stays offered
	mineClick clickable
	snapshots clickable
	list      widget.List

	part     choice // what the form shows: the usual things, or those of tuning
	tuning   tuning
	tuneList widget.List

	manifest mojang.Manifest
	err      error
	shown    []*versionItem // versions matching the filter
	version  string
	has      func(game string) bool // whether the loader is made for it, nil until that is known
	hasErr   error

	before         string // state when nothing was changed yet
	focused        bool
	saving         bool
	cancel, submit clickable
	retry          clickable
}

type versionItem struct {
	mojang.Version
	click clickable
}

// openForm shows the form for a new instance, or for changing an old one.
func openForm(a *App, old *core.Instance) {
	if old != nil && a.occupied(old) {
		return
	}
	n := rand.Uint32()
	f := &instanceForm{app: a, old: old, seed: n, scene: int(n % uint32(len(scene.All))), scenes: make([]clickable, len(scene.All))}
	f.mb = a.settings.MemoryMB
	f.loader = core.Loaders[max(slices.Index(core.Loaders, a.settings.Loader), 0)]
	f.groups = a.library.groups(a.settings.Groups)
	f.picks = make([]clickable, len(f.groups))
	f.name.SingleLine, f.name.MaxLen = true, 80
	f.group.SingleLine, f.group.MaxLen = true, 40
	f.filter.SingleLine = true
	if old != nil {
		f.name.SetText(old.Name)
		f.name.SetCaret(f.name.Len(), f.name.Len())
		f.group.SetText(old.Group)
		f.picture, f.mine = old.Picture, old.Picture
		f.mb, f.version = old.MemoryMB, old.GameVersion
		f.loader = core.Loaders[max(slices.Index(core.Loaders, old.Loader), 0)]
		f.number = old.LoaderVersion
		w := worldOf(*old)
		f.seed = w.seed
		f.scene = max(slices.IndexFunc(scene.All, func(s scene.Scene) bool { return s.ID == w.scene }), 0)
	}
	f.tuning.set(old)
	f.before = f.state()
	f.load()
	a.goTo(pageForm)
	a.form = f
}

// openFormIn shows the form for a new instance in a group.
func openFormIn(a *App, group string) {
	openForm(a, nil)
	a.form.group.SetText(group)
	a.form.before = a.form.state()
}

// state is everything the user can change, to tell whether they did.
func (f *instanceForm) state() string {
	u := &f.tuning
	return fmt.Sprintf("%q", []any{f.name.Text(), f.group.Text(), f.version, f.loader, f.number, f.mb, f.scene, f.seed, f.picture,
		u.java.Text(), u.options.Text(), u.window.index, u.width.Text(), u.height.Text()})
}

// unsaved reports whether leaving the page would lose something.
func (a *App) unsaved() bool {
	f := a.form
	return a.page == pageForm && f != nil && !f.saving && f.state() != f.before
}

// leave does something that ends the form, after asking if that loses changes.
func (a *App) leave(do func()) {
	if !a.unsaved() {
		do()
		return
	}
	a.ask(lang.T("Leave without saving?"), lang.T("What you changed here is lost."), lang.T("Keep editing"), lang.T("Leave"), do)
}

func (f *instanceForm) world() world { return world{scene.All[f.scene].ID, f.seed} }

func (f *instanceForm) load() {
	f.err = nil
	clear(f.app.games) // there may be new ones
	f.findGames()
	f.app.gameVersions(func(m mojang.Manifest, err error) {
		if f.err = err; err == nil {
			f.setManifest(m)
		}
	})
}

// findGames finds out which versions of Minecraft the loader is made for.
func (f *instanceForm) findGames() {
	l := f.loader
	f.has, f.hasErr = nil, nil
	f.app.gamesFor(l, func(has func(string) bool, err error) {
		if f.loader != l {
			return // the user has gone on
		}
		f.has, f.hasErr = has, err
		f.settle()
	})
}

// settle leaves a version that the loader is not made for, and shows the others.
func (f *instanceForm) settle() {
	if f.has != nil && f.version != "" && !f.kept() && !f.has(f.version) {
		fits := func(v mojang.Version) bool { return f.has(v.ID) }
		i := slices.IndexFunc(f.manifest.Versions, func(v mojang.Version) bool { return v.Type == mojang.Release && fits(v) })
		if i < 0 {
			i = slices.IndexFunc(f.manifest.Versions, fits)
		}
		if i >= 0 {
			same := f.state() == f.before
			f.choose(f.loader, f.manifest.Versions[i].ID)
			if same { // it was not the user who chose it
				f.before = f.state()
			}
		}
	}
	f.refilter()
	f.reveal()
}

// kept reports whether the instance still runs on what it did before.
func (f *instanceForm) kept() bool {
	return f.old != nil && f.loader == f.old.Loader && f.version == f.old.GameVersion
}

// gamesFor tells which versions of Minecraft a loader is made for. That is at
// once if it is known already.
func (a *App) gamesFor(l core.Loader, got func(has func(game string) bool, err error)) {
	if has := a.games[l]; has != nil {
		got(has, nil)
		return
	}
	if !launch.Asks(l) {
		got(func(game string) bool { return launch.Supports(l, game) == nil }, nil)
		return
	}
	a.async(func() func() {
		has, err := a.loaderGames(context.Background(), l)
		return func() {
			if err == nil {
				a.games[l] = has
			}
			got(has, err)
		}
	})
}

// gameVersions gives the cached version list at once, then the current one.
func (a *App) gameVersions(got func(mojang.Manifest, error)) {
	path := filepath.Join(a.dir.Cache(), "versions.json")
	fresh := false
	a.async(func() func() {
		var m mojang.Manifest
		if core.ReadJSON(path, &m) != nil {
			return nil // nothing cached yet
		}
		return func() {
			if !fresh {
				got(m, nil)
			}
		}
	})
	a.async(func() func() {
		m, err := mojang.FetchManifest(context.Background())
		if err == nil {
			// Only a cache: if this fails the list is fetched again next time.
			_ = core.WriteJSON(path, m)
		}
		return func() {
			fresh = err == nil
			got(m, err)
		}
	})
}

func (f *instanceForm) setManifest(m mojang.Manifest) {
	f.manifest = m
	if f.version == "" {
		same := f.state() == f.before
		f.version = launch.GameFor(f.loader, m.Latest.Release)
		if same { // it was not the user who chose it
			f.before = f.state()
		}
	}
	f.settle()
}

// reveal brings the chosen version into view.
func (f *instanceForm) reveal() {
	if i := slices.IndexFunc(f.shown, func(v *versionItem) bool { return v.ID == f.version }); i >= 0 {
		f.list.ScrollTo(i)
	}
}

func (f *instanceForm) refilter() {
	text := strings.ToLower(strings.TrimSpace(f.filter.Text()))
	f.shown = f.shown[:0]
	for _, v := range f.manifest.Versions {
		if v.ID != f.version && (f.has == nil || !f.has(v.ID)) {
			continue
		}
		if (v.Type == mojang.Release || f.app.settings.Snapshots || v.ID == f.version) && strings.Contains(strings.ToLower(v.ID), text) {
			f.shown = append(f.shown, &versionItem{Version: v})
		}
	}
}

func (f *instanceForm) update(gtx layout.Context) {
	a := f.app
	if !f.focused {
		f.focused = true
		gtx.Execute(key.FocusCmd{Tag: &f.name})
	}
	f.part.update(gtx, 2)
	f.tuning.update(gtx, f)
	changed(gtx, &f.name)
	changed(gtx, &f.group)
	for i, g := range f.groups {
		if f.picks[i].Clicked(gtx) {
			if f.group.Text() == g {
				g = ""
			}
			f.group.SetText(g)
		}
	}
	f.mb = f.memory.update(gtx, f.mb)
	if changed(gtx, &f.filter) {
		f.refilter()
		f.list.Position = layout.Position{}
	}
	if f.snapshots.Clicked(gtx) {
		a.settings.Snapshots = !a.settings.Snapshots
		a.saveSettings()
		f.refilter()
	}
	if f.pickLoad.Clicked(gtx) {
		a.pickFrom(loaderNames(), slices.Index(core.Loaders, f.loader), func(i int) {
			l := core.Loaders[i]
			f.choose(l, launch.GameFor(l, f.version))
			f.findGames()
		})
	}
	if f.pickNum.Clicked(gtx) && !f.asking {
		f.askNumber()
	}
	for _, v := range f.shown {
		if v.click.Clicked(gtx) {
			f.choose(f.loader, v.ID)
		}
	}
	if f.retry.Clicked(gtx) {
		f.load()
	}
	for i := range f.scenes {
		if f.scenes[i].Clicked(gtx) {
			f.scene, f.picture = i, ""
		}
	}
	if f.shuffle.Clicked(gtx) {
		f.seed, f.picture = rand.Uint32(), ""
	}
	if f.mineClick.Clicked(gtx) {
		f.picture = f.mine
	}
	if f.fromPack.Clicked(gtx) {
		a.pickFrom([]string{lang.T("A modpack file"), lang.T("Prism, MultiMC or Modrinth App")}, -1, func(i int) {
			if i == 0 {
				a.leave(a.pickPack)
			} else {
				a.leave(a.openImport)
			}
		})
	}
	if f.own.Clicked(gtx) {
		a.pickPicture(func(file string) { f.picture, f.mine = file, file })
	}
	if f.cancel.Clicked(gtx) || pressed(gtx, key.NameEscape) != "" {
		a.leave(func() { a.goTo(pageLibrary) })
		gtx.Execute(op.InvalidateCmd{})
	}
	if f.submit.Clicked(gtx) && f.ready() {
		if err := launch.Supports(f.loader, f.version); err != nil {
			a.fail(sentence(err))
			return
		}
		var in core.Instance
		if f.old != nil {
			in = *f.old
		}
		if err := f.tuning.get(&in); err != nil {
			f.part.index = 1
			a.fail(sentence(err))
			return
		}
		f.saving = true
		in.Name, in.Group = f.instanceName(), f.group.Text()
		in.GameVersion, in.Loader, in.LoaderVersion = f.version, f.loader, f.number
		in.MemoryMB = f.mb
		in.Scene, in.Seed, in.Picture = scene.All[f.scene].ID, f.seed, f.picture
		a.async(func() func() {
			var err error
			if f.old != nil {
				err = a.dir.SaveInstance(in)
			} else {
				in, err = a.dir.CreateInstance(in)
			}
			return func() {
				f.saving = false
				if err != nil {
					a.fail(lang.T("Could not save %s. %s", in.Name, err.Error()))
					return
				}
				if a.form == f { // the user may have gone elsewhere
					a.goTo(pageLibrary)
				}
				a.library.selected = in.ID
				a.library.reload(a)
			}
		})
	}
}

// choose sets what the instance runs on. The loader's version only goes with
// the rest of it.
func (f *instanceForm) choose(l core.Loader, version string) {
	if l == f.loader && version == f.version {
		return
	}
	f.loader, f.version, f.number = l, version, ""
	if f.kept() {
		f.number = f.old.LoaderVersion
	}
}

// askNumber gets the versions of the loader and opens a menu with them.
func (f *instanceForm) askNumber() {
	a, l, game := f.app, f.loader, f.version
	f.asking = true
	a.async(func() func() {
		list, best, err := a.loaderVersions(context.Background(), l, game)
		return func() {
			f.asking = false
			if a.form != f || a.modal != nil || f.loader != l || f.version != game {
				return // the user has gone on
			}
			if err != nil {
				a.fail(sentence(err))
				return
			}
			names, chosen := []string{lang.T("Recommended, %s", launch.ShortNumber(game, best))}, 0
			for i, v := range list {
				names = append(names, launch.ShortNumber(game, v))
				if f.number != "" && names[i+1] == launch.ShortNumber(game, f.number) {
					chosen = i + 1
				}
			}
			a.pickFrom(names, chosen, func(i int) {
				f.number = ""
				if i > 0 {
					f.number = list[i-1]
				}
			})
		}
	})
}

// ready also waits for the answer whether the version and the loader go
// together. Without one, such as when offline, the user may go on.
func (f *instanceForm) ready() bool {
	return f.version != "" && !f.saving && (f.has != nil || f.hasErr != nil || f.kept())
}

// instanceName falls back to a description when the user typed no name.
func (f *instanceForm) instanceName() string {
	if n := strings.TrimSpace(f.name.Text()); n != "" {
		return n
	}
	return describe(core.Instance{GameVersion: f.version, Loader: f.loader})
}

func (f *instanceForm) layout(gtx layout.Context) layout.Dimensions {
	f.update(gtx)
	t := f.app.theme
	head, done := lang.T("New instance"), lang.T("Create instance")
	if f.old != nil {
		head, done = lang.T("Edit instance"), lang.T("Save changes")
	}
	size := gtx.Constraints.Max
	left := unit.Dp(24)
	if f.app.minimal() { // in the middle, as there is no world to see beside it
		left = max(left, (gtx.Metric.PxToDp(size.X)-560)/2)
	}
	layout.Inset{Top: 8, Left: left, Bottom: 24}.Layout(gtx, width(560, func(gtx layout.Context) layout.Dimensions {
		return panel(gtx, pad(18, 22, func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return row(gtx, layout.Flexed(1, t.strong(title, white, head)),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return f.part.layout(gtx, t, lang.T("General"), lang.T("Java and window"))
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if f.old != nil {
								return layout.Dimensions{}
							}
							return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return t.button(gtx, &f.fromPack, stone, &iconFolder, lang.T("Import"))
							})
						}))
				}),
				gap(10),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if f.part.index == 1 {
						return layout.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return f.tuning.layout(gtx, f) })
					}
					return f.general(gtx)
				}),
				gap(14),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return row(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.button(gtx, &f.cancel, stone, nil, lang.T("Cancel"))
						}), gap(8),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if !f.ready() {
								gtx = gtx.Disabled()
							}
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return t.button(gtx, &f.submit, gold, nil, done)
						}))
				}),
			)
		}))
	}))
	return layout.Dimensions{Size: size}
}

// general is the part of the form with what makes instances different.
func (f *instanceForm) general(gtx layout.Context) layout.Dimensions {
	t := f.app.theme
	return column(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			hint := lang.T("Name")
			if f.version != "" {
				hint = f.instanceName()
			}
			return row(gtx,
				layout.Flexed(0.62, func(gtx layout.Context) layout.Dimensions { return t.input(gtx, &f.name, nil, hint) }),
				gap(8),
				layout.Flexed(0.38, func(gtx layout.Context) layout.Dimensions { return t.input(gtx, &f.group, nil, lang.T("Group")) }))
		}),
		layout.Rigid(f.groupPicks),
		gap(14),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			name := lang.T(scene.All[f.scene].Name)
			if f.picture != "" {
				name = lang.T("Your picture")
			}
			return row(gtx, layout.Flexed(1, t.strong(label, white, name)),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &f.own, stone, &iconPicture, lang.T("Picture or GIF"))
				}), gap(6),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &f.shuffle, stone, &iconDice, lang.T("Shuffle"))
				}))
		}),
		gap(6),
		layout.Rigid(f.worlds),
		gap(14),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Flexed(1, t.strong(label, white, lang.T("Mod loader"))),
				layout.Rigid(t.strong(label, white, memoryTitle(f.mb))), gap(10),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return f.memory.layout(gtx, t, f.mb) }))
		}),
		gap(6),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			menu := func(c *clickable, name, value string) layout.FlexChild {
				return layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return t.menuButton(gtx, c, name, value)
				})
			}
			parts := []layout.FlexChild{menu(&f.pickLoad, lang.T("Mod loader"), f.loader.String())}
			if f.loader != core.Vanilla && !launch.Fixed(f.loader) && f.version != "" {
				number := lang.T("Recommended version")
				if f.asking {
					number = lang.T("Asking for versions")
				} else if f.number != "" {
					number = lang.T("Version %s", launch.ShortNumber(f.version, f.number))
				}
				parts = append(parts, gap(8), menu(&f.pickNum, lang.T("Loader version"), number))
			}
			return row(gtx, parts...)
		}),
		gap(14),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return t.input(gtx, &f.filter, &iconSearch, lang.T("Find a Minecraft version"))
				}), gap(12),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.checkbox(gtx, &f.snapshots, f.app.settings.Snapshots, lang.T("Show snapshots"))
				}))
		}),
		gap(6),
		layout.Flexed(1, f.versions),
	)
}

// groupPicks offers the groups that exist already.
func (f *instanceForm) groupPicks(gtx layout.Context) layout.Dimensions {
	if len(f.groups) == 0 {
		return layout.Dimensions{}
	}
	t := f.app.theme
	return layout.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
		children := []layout.FlexChild{layout.Rigid(t.text(small, regular, mist, lang.T("Put it in"))), gap(4)}
		for i, g := range f.groups {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				face, fg := pebble, mist
				if strings.TrimSpace(f.group.Text()) == g {
					face, fg = stone, white
				}
				return f.picks[i].block(gtx, lang.T("Group %s", g), face, 2, 10, t.strong(14, fg, g))
			}))
		}
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(4)}.Layout(gtx, children...)
	})
}

// worlds draws one small picture per scene, all grown from the same seed.
func (f *instanceForm) worlds(gtx layout.Context) layout.Dimensions {
	space, n := gtx.Dp(6), len(f.scenes)
	first := 0
	if f.mine != "" {
		first = 1 // the user's picture comes before the worlds
	}
	side := (gtx.Constraints.Max.X - space*(n+first-1)) / (n + first)
	children := make([]layout.FlexChild, n+first)
	if first == 1 {
		children[0] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			c, size := &f.mineClick, image.Pt(side, side)
			return c.layout(gtx, lang.T("Your picture"), func(gtx layout.Context) layout.Dimensions {
				chosen := f.picture != ""
				semantic.SelectedOp(chosen).Add(gtx.Ops)
				defer rounded(gtx, image.Rectangle{Max: size}).Push(gtx.Ops).Pop()
				f.app.ownPicture(gtx, f.mine, size)
				if chosen {
					frame(gtx, gold, image.Rectangle{Max: size})
				} else if c.Hovered() {
					frame(gtx, mist, image.Rectangle{Max: size})
				}
				return layout.Dimensions{Size: size}
			})
		})
	}
	for i := range f.scenes {
		children[first+i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			c, size := &f.scenes[i], image.Pt(side, side)
			return c.layout(gtx, scene.All[i].Name, func(gtx layout.Context) layout.Dimensions {
				chosen := i == f.scene && f.picture == ""
				semantic.SelectedOp(chosen).Add(gtx.Ops)
				shape := round(gtx, image.Rectangle{Max: size})
				if p := f.app.thumb(world{scene.All[i].ID, f.seed}, false); p != nil {
					p.draw(gtx, shape, scene.Landmark(uint64(f.seed)))
				} else {
					sheet(gtx, hollow, shape.Rect)
				}
				if chosen {
					frame(gtx, gold, image.Rectangle{Max: size})
				} else if c.Hovered() {
					frame(gtx, mist, image.Rectangle{Max: size})
				}
				return layout.Dimensions{Size: size}
			})
		})
	}
	return layout.Flex{Gap: space}.Layout(gtx, children...)
}

func (f *instanceForm) versions(gtx layout.Context) layout.Dimensions {
	t := f.app.theme
	gtx.Constraints.Min = gtx.Constraints.Max
	err := f.hasErr
	if len(f.manifest.Versions) == 0 && f.err != nil {
		err = f.err
	}
	switch {
	case err != nil:
		return t.message(gtx, lang.T("The version list did not load"), err.Error(), func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &f.retry, stone, nil, lang.T("Try again"))
		})
	case len(f.manifest.Versions) == 0:
		return t.message(gtx, lang.T("Loading versions"), lang.T("Asking Mojang for the current list."), nil)
	case f.has == nil:
		return t.message(gtx, lang.T("Loading versions"), lang.T("Asking which ones %s is made for.", f.loader.String()), nil)
	case len(f.shown) == 0:
		return t.message(gtx, lang.T("No version matches"), lang.T("Check the number, or turn on snapshots to include test versions."), nil)
	}
	return t.list(gtx, &f.list, len(f.shown), func(gtx layout.Context, i int) layout.Dimensions {
		v := f.shown[i]
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return v.click.layout(gtx, v.ID, func(gtx layout.Context) layout.Dimensions {
			return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				r := image.Rectangle{Max: gtx.Constraints.Min}
				if v.ID == f.version {
					sheet(gtx, stone, r)
				} else if v.click.Hovered() {
					sheet(gtx, pebble, r)
				}
				return layout.Dimensions{Size: r.Max}
			}, pad(6, 14, func(gtx layout.Context) layout.Dimensions {
				fg := mist
				if v.ID == f.version {
					fg = white
				}
				return row(gtx,
					layout.Flexed(1, t.text(body, medium, white, v.ID)),
					layout.Rigid(t.text(small, regular, fg, lang.Date(v.ReleaseTime, "2 Jan 2006"))))
			}))
		})
	})
}
