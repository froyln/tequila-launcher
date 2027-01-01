package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// saves is the page with the worlds of an instance and their backups.
type saves struct {
	id      string // of the instance
	worlds  []*save
	backups []*save
	loaded  bool
	turn    int // of the last reload
	err     error
	tab     choice
	list    widget.List

	back, folder, add, stop clickable
}

// save is a world, or a backup of one.
type save struct {
	mods.World
	backup mods.Backup // without a path if it is a world
	path   string      // key of the line
	bytes  int64       // or -1 until it is known

	main, copy, open, remove clickable
}

const (
	tabWorlds = iota
	tabBackups
)

func (a *App) openSaves(it *instanceItem) {
	a.saves = saves{id: it.ID}
	a.goTo(pageSaves)
}

func (p *saves) reload(a *App) {
	id, last := p.id, a.turn(&p.turn)
	a.async(func() func() {
		worlds, err := mods.Worlds(a.dir, id)
		backups, err2 := mods.Backups(a.dir, id)
		return func() {
			if !last() {
				return
			}
			keep := func(old []*save, path string) *save { // or a click under way would be lost
				if i := slices.IndexFunc(old, func(s *save) bool { return s.path == path }); i >= 0 {
					return old[i]
				}
				return &save{path: path, bytes: -1}
			}
			var ws, bs []*save
			for _, w := range worlds {
				s := keep(p.worlds, filepath.Join(a.dir.GameDir(id), "saves", w.Folder))
				s.World = w
				ws = append(ws, s)
			}
			for _, b := range backups {
				s := keep(p.backups, b.Path)
				s.backup, s.bytes = b, b.Bytes
				s.World = mods.World{Folder: b.Folder, Name: b.Name, Saved: b.Made, GameVersion: b.GameVersion}
				bs = append(bs, s)
			}
			p.worlds, p.backups, p.loaded, p.err = ws, bs, true, errors.Join(err, err2)
			a.async(func() func() { // large ones take a while
				sizes := make([]int64, len(ws))
				for i, s := range ws {
					sizes[i] = core.Size(s.path)
				}
				return func() {
					for i, s := range ws {
						s.bytes = sizes[i]
					}
				}
			})
		}
	})
}

// work does something with worlds that takes a while, for the instances that it
// concerns. Nobody plays with them or changes them in the meantime.
func (p *saves) work(a *App, verb string, concerned []*instanceItem, do func(context.Context, *mods.Job) error, done string) {
	for _, it := range concerned {
		if a.active(it.ID) != nil {
			a.say(lang.T("%s is in use. Stop it first.", it.Name))
			return
		}
		if a.occupied(&it.Instance) {
			return
		}
	}
	var keys []string
	for _, it := range concerned {
		keys = append(keys, jobKey(it.ID, "", "world"))
	}
	ctx, j := a.begin(keys[0], "")
	j.does = verb
	for _, key := range keys[1:] {
		a.jobs[key] = j
	}
	a.async(func() func() {
		defer j.cancel()
		err := do(ctx, &j.Job)
		return func() {
			for _, key := range keys {
				delete(a.jobs, key)
			}
			switch {
			case errors.Is(err, context.Canceled):
			case err != nil:
				a.fail(sentence(err))
			default:
				a.say(done)
			}
			p.reload(a)
			a.library.reload(a)
		}
	})
}

func (p *saves) update(gtx layout.Context, a *App, it *instanceItem) {
	if p.back.Clicked(gtx) || pressed(gtx, key.NameEscape) != "" {
		a.goTo(pageLibrary)
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	if p.tab.update(gtx, 2) {
		p.list.Position = layout.Position{}
	}
	if p.folder.Clicked(gtx) {
		a.open(filepath.Join(a.dir.GameDir(it.ID), []string{"saves", "backups"}[p.tab.index]))
	}
	if p.add.Clicked(gtx) {
		p.pick(a, it)
	}
	if p.stop.Clicked(gtx) {
		if j := a.jobs[jobKey(it.ID, "", "world")]; j != nil {
			j.cancel()
		}
	}
	one := []*instanceItem{it}
	for _, s := range p.worlds {
		if s.main.Clicked(gtx) {
			p.work(a, lang.T("Backing up"), one, func(ctx context.Context, j *mods.Job) error {
				return mods.MakeBackup(ctx, a.dir, it.ID, s.Folder, j)
			}, lang.T("Backed up %s.", s.Name))
		}
		if s.copy.Clicked(gtx) {
			p.copyTo(a, it, s)
		}
		if s.open.Clicked(gtx) {
			a.open(s.path)
		}
		if s.remove.Clicked(gtx) {
			a.ask(lang.T("Move %s to the trash?", s.Name), lang.T("You can put it back from the trash, which is in Settings under Files. Its backups stay."), lang.T("Keep it"), lang.T("Move to trash"), func() {
				p.drop(a, it, func() error { _, err := a.dir.TrashWorld(it.ID, s.Folder); return err })
			})
		}
	}
	for _, s := range p.backups {
		if s.main.Clicked(gtx) {
			p.restore(a, it, s.backup)
		}
		if s.remove.Clicked(gtx) {
			a.ask(lang.T("Move this backup to the trash?"), lang.T("It is of %s, made %s. You can put it back from the trash, which is in Settings under Files.", s.Name, when(s.Saved, time.Now())), lang.T("Keep it"), lang.T("Move to trash"), func() {
				p.drop(a, it, func() error { return a.dir.TrashFile(s.path) })
			})
		}
	}
}

// drop moves something to the trash.
func (p *saves) drop(a *App, it *instanceItem, do func() error) {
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
				a.fail(lang.T("It could not be moved to the trash. %s", sentence(err)))
			}
			p.reload(a)
			a.library.reload(a)
		}
	})
}

// older reports whether a world was saved with a newer Minecraft than that of
// the instance, which would damage it. The names of snapshots say nothing about
// that.
func older(it *instanceItem, version string) bool {
	number := func(v string) bool { return v != "" && strings.Trim(v, "0123456789.") == "" }
	return number(version) && number(it.GameVersion) && content.CompareGames(it.GameVersion, version) < 0
}

// careful asks first if the world is too new for the instance.
func (a *App) careful(it *instanceItem, name, version string, do func()) {
	if !older(it, version) {
		do()
		return
	}
	a.ask(lang.T("%s is too new for %s", name, it.Name), lang.T("It was last played with Minecraft %s, and %s has %s. An older Minecraft can damage a world or refuse to open it. The original stays as it is.", version, it.Name, it.GameVersion), lang.T("Cancel"), lang.T("Add it anyway"), do)
}

// copyTo asks for the instance that gets a copy of a world.
func (p *saves) copyTo(a *App, it *instanceItem, s *save) {
	all := slices.Clone(a.library.items)
	names := make([]string, len(all))
	for i, o := range all {
		names[i] = o.Name
		if o == it {
			names[i] += lang.T(", this one")
		}
	}
	a.pickFrom(names, -1, func(i int) {
		to := all[i]
		a.careful(to, s.Name, s.GameVersion, func() {
			concerned := []*instanceItem{it}
			if to != it {
				concerned = append(concerned, to)
			}
			p.work(a, lang.T("Copying"), concerned, func(ctx context.Context, j *mods.Job) error {
				return mods.CopyWorld(ctx, a.dir, it.ID, s.Folder, to.ID, j)
			}, lang.T("Copied %s to %s.", s.Name, to.Name))
		})
	})
}

func (p *saves) restore(a *App, it *instanceItem, b mods.Backup) {
	do := func(replace bool) func() {
		return func() {
			a.careful(it, b.Name, b.GameVersion, func() {
				p.work(a, lang.T("Restoring"), []*instanceItem{it}, func(ctx context.Context, j *mods.Job) error {
					return mods.Restore(ctx, a.dir, it.ID, b, replace, j)
				}, lang.T("%s is back.", b.Name))
			})
		}
	}
	if !slices.ContainsFunc(p.worlds, func(s *save) bool { return s.Folder == b.Folder }) {
		do(false)()
		return
	}
	a.offer(lang.T("Replace %s?", b.Name), lang.T("The backup was made %s. The world as it is now goes to the trash, or you can keep both.", when(b.Made, time.Now())), lang.T("Keep both"), do(false), lang.T("Replace"), do(true))
}

// pick adds a world from a file, such as a map that somebody made.
func (p *saves) pick(a *App, it *instanceItem) {
	if a.pick == nil || a.picking {
		return
	}
	a.picking = true
	a.async(func() func() {
		b, err := func() (b mods.Backup, err error) {
			f, err := a.pick(".zip")
			if err != nil {
				return b, err
			}
			defer f.Close()
			file, ok := f.(*os.File) // as on all systems with a desktop
			if !ok {
				return b, errors.New(lang.T("the file cannot be opened"))
			}
			return mods.ReadBackup(file.Name())
		}()
		return func() {
			a.picking = false
			switch {
			case errors.Is(err, explorer.ErrUserDecline):
			case err != nil:
				a.fail(sentence(err))
			default:
				a.careful(it, b.Name, b.GameVersion, func() {
					p.work(a, lang.T("Adding"), []*instanceItem{it}, func(ctx context.Context, j *mods.Job) error {
						return mods.Restore(ctx, a.dir, it.ID, b, false, j)
					}, lang.T("Added %s.", b.Name))
				})
			}
		}
	})
}

func (p *saves) layout(gtx layout.Context, a *App) layout.Dimensions {
	t, it := a.theme, a.library.instance(p.id)
	if it == nil { // removed in the meantime
		a.goTo(pageLibrary)
		gtx.Execute(op.InvalidateCmd{})
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	p.update(gtx, a, it)
	names := []string{lang.T("Worlds"), lang.T("Backups")}
	for i, n := range []int{len(p.worlds), len(p.backups)} {
		if n > 0 {
			names[i] += fmt.Sprintf(" (%d)", n)
		}
	}
	return layout.Inset{Top: 12, Left: 24, Right: 24}.Layout(gtx, width(1000, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return row(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.iconButtonAt(gtx, &p.back, &iconBack, lang.T("Back to instances"), layout.SW)
					}), gap(14),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return column(gtx, layout.Rigid(t.strong(heading, white, lang.T("Worlds of %s", it.Name))), layout.Rigid(t.text(small, medium, mist, describe(it.Instance))))
					}), gap(12),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						key := jobKey(it.ID, "", "world")
						if j := a.jobs[key]; j != nil {
							text, _ := a.progress(gtx, key, j.verb())
							return layout.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return t.button(gtx, &p.stop, stone, &iconClose, text)
							})
						}
						return layout.Dimensions{}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.button(gtx, &p.folder, stone, &iconFolder, lang.T("Open folder"))
					}), gap(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.button(gtx, &p.add, gold, &iconPlus, lang.T("Add a world"))
					}))
			}), gap(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return p.tab.layout(shrinkTo(gtx), t, names...) }), gap(12),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				list := p.worlds
				if p.tab.index == tabBackups {
					list = p.backups
				}
				switch {
				case !p.loaded:
					return layout.Dimensions{Size: gtx.Constraints.Max}
				case p.err != nil:
					return t.message(gtx, lang.T("The worlds cannot be listed"), sentence(p.err), nil)
				case len(list) == 0 && p.tab.index == tabBackups:
					return t.message(gtx, lang.T("No backups yet"), lang.T("Back up a world before you change mods or the version of Minecraft. Backups that you make in the game show up here as well."), nil)
				case len(list) == 0:
					return t.message(gtx, lang.T("No worlds yet"), lang.T("Play and make one, or add one that you downloaded as a zip file."), nil)
				}
				return t.list(gtx, &p.list, len(list), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Inset{Bottom: 6, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return p.line(gtx, a, it, list[i]) })
				})
			}))
	}))
}

func (p *saves) line(gtx layout.Context, a *App, it *instanceItem, s *save) layout.Dimensions {
	t, isWorld := a.theme, s.backup.Path == ""
	detail := lang.T("Saved %s", when(s.Saved, time.Now()))
	if !isWorld {
		detail = lang.T("Made %s", when(s.Saved, time.Now()))
	}
	if s.GameVersion != "" {
		detail += lang.T(", Minecraft %s", s.GameVersion)
	}
	if s.Folder != s.Name {
		detail += lang.T(", folder %s", s.Folder)
	}
	size := ""
	if s.bytes >= 0 {
		size = gigabytes(s.bytes)
	}
	name := s.Name
	if !isWorld {
		name += lang.T(" from %s", when(s.Saved, time.Now())) // several have the same
	}
	icon := func(c *clickable, ic *icon, what string) []layout.FlexChild {
		return []layout.FlexChild{gap(6), layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.iconButton(gtx, c, ic, what) })}
	}
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return flat(gtx, obsidian) }, pad(8, 10, func(gtx layout.Context) layout.Dimensions {
		do := lang.T("Back up")
		if !isWorld {
			do = lang.T("Restore")
		}
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := image.Pt(gtx.Dp(40), gtx.Dp(40))
				if isWorld {
					if pic := a.worldIcon(s.path); pic != nil {
						defer rounded(gtx, image.Rectangle{Max: size}).Push(gtx.Ops).Pop()
						return coverAt(gtx, pic.img, size, 0.5)
					}
				}
				defer rounded(gtx, image.Rectangle{Max: size}).Push(gtx.Ops).Pop()
				fill(gtx, pebble, image.Rectangle{Max: size})
				gtx.Constraints = layout.Exact(size)
				return layout.Center.Layout(gtx, iconWorld.layout(20, mist))
			}), gap(12),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return column(gtx, layout.Rigid(t.strong(label, white, s.Name)), layout.Rigid(t.text(small, regular, mist, detail)))
			}), gap(12),
			layout.Rigid(t.text(small, regular, mist, size)), gap(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.main.block(gtx, do+" "+name, stone, 8, 16, t.strong(label, white, do))
			}),
		}
		if isWorld {
			children = append(children, icon(&s.copy, &iconCopy, lang.T("Copy %s", name))...)
			children = append(children, icon(&s.open, &iconFolder, lang.T("Open the folder of %s", name))...)
		}
		children = append(children, icon(&s.remove, &iconTrash, lang.T("Move %s to the trash", name))...)
		return row(gtx, children...)
	}))
}

// worldIcon is the picture that the game made of a world, once it is loaded.
func (a *App) worldIcon(folder string) *picture {
	return a.local.get("icon "+folder, false, func() (image.Image, error) {
		return loadShot(filepath.Join(folder, "icon.png"), image.Pt(80, 80), true)
	})
}

// when tells the day and the time.
func when(then, now time.Time) string {
	return lang.T("%s at %s", ago(then, now), then.In(now.Location()).Format("15:04"))
}
