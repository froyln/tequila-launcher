package ui

import (
	"context"
	"image"
	"math/rand/v2"
	"path/filepath"
	"strings"

	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/mojang"
	"github.com/froyln/tequila-launcher/internal/scene"
)

// createForm is the page for making a new instance. The world being chosen
// fills the window behind it.
type createForm struct {
	app       *App
	name      widget.Editor
	filter    widget.Editor
	loader    choice
	scenes    []clickable
	scene     int
	seed      uint32
	shuffle   clickable
	snapshots clickable
	list      widget.List

	manifest mojang.Manifest
	err      error
	shown    []*versionItem // versions matching the filter
	version  string

	focused        bool
	saving         bool
	cancel, submit clickable
	retry          clickable
}

type versionItem struct {
	mojang.Version
	click clickable
}

func openCreate(a *App) {
	n := rand.Uint32()
	f := &createForm{app: a, seed: n, scene: int(n % uint32(len(scene.All))), scenes: make([]clickable, len(scene.All))}
	f.name.SingleLine, f.name.MaxLen = true, 80
	f.filter.SingleLine = true
	f.load()
	a.create, a.page = f, pageCreate
}

func (f *createForm) world() world { return world{scene.All[f.scene].ID, f.seed} }

// load shows the cached version list at once, then the current one.
func (f *createForm) load() {
	f.err = nil
	a := f.app
	path := filepath.Join(a.dir.Cache(), "versions.json")
	a.async(func() func() {
		var m mojang.Manifest
		if core.ReadJSON(path, &m) != nil {
			return nil // nothing cached yet
		}
		return func() {
			if len(f.manifest.Versions) == 0 {
				f.setManifest(m)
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
			if err != nil {
				f.err = err
				return
			}
			f.setManifest(m)
		}
	})
}

func (f *createForm) setManifest(m mojang.Manifest) {
	f.manifest = m
	if f.version == "" {
		f.version = m.Latest.Release
	}
	f.refilter()
}

func (f *createForm) refilter() {
	text := strings.ToLower(strings.TrimSpace(f.filter.Text()))
	f.shown = f.shown[:0]
	for _, v := range f.manifest.Versions {
		if (v.Type == mojang.Release || f.app.settings.Snapshots) && strings.Contains(strings.ToLower(v.ID), text) {
			f.shown = append(f.shown, &versionItem{Version: v})
		}
	}
}

func (f *createForm) update(gtx layout.Context) {
	a := f.app
	if !f.focused {
		f.focused = true
		gtx.Execute(key.FocusCmd{Tag: &f.name})
	}
	changed(gtx, &f.name)
	if changed(gtx, &f.filter) {
		f.refilter()
		f.list.Position = layout.Position{}
	}
	if f.snapshots.Clicked(gtx) {
		a.settings.Snapshots = !a.settings.Snapshots
		a.saveSettings()
		f.refilter()
	}
	f.loader.update(gtx, len(core.Loaders))
	for _, v := range f.shown {
		if v.click.Clicked(gtx) {
			f.version = v.ID
		}
	}
	if f.retry.Clicked(gtx) {
		f.load()
	}
	for i := range f.scenes {
		if f.scenes[i].Clicked(gtx) {
			f.scene = i
		}
	}
	if f.shuffle.Clicked(gtx) {
		f.seed = rand.Uint32()
	}
	if f.cancel.Clicked(gtx) || pressed(gtx, key.NameEscape) != "" {
		a.goTo(pagePlay)
		gtx.Execute(op.InvalidateCmd{})
	}
	if f.submit.Clicked(gtx) && f.ready() {
		f.saving = true
		in := core.Instance{
			Name:        f.instanceName(),
			GameVersion: f.version,
			Loader:      core.Loaders[f.loader.index],
			MemoryMB:    a.settings.MemoryMB,
			Scene:       scene.All[f.scene].ID,
			Seed:        f.seed,
		}
		a.async(func() func() {
			in, err := a.dir.CreateInstance(in)
			return func() {
				f.saving = false
				if err != nil {
					a.fail("Could not create " + in.Name + ". " + err.Error())
					return
				}
				if a.create == f { // the user may have gone elsewhere
					a.goTo(pagePlay)
				}
				a.library.selected = in.ID
				a.library.reload(a)
			}
		})
	}
}

func (f *createForm) ready() bool { return f.version != "" && !f.saving }

// instanceName falls back to a description when the user typed no name.
func (f *createForm) instanceName() string {
	if n := strings.TrimSpace(f.name.Text()); n != "" {
		return n
	}
	return describe(core.Instance{GameVersion: f.version, Loader: core.Loaders[f.loader.index]})
}

func (f *createForm) layout(gtx layout.Context) layout.Dimensions {
	f.update(gtx)
	t := f.app.theme
	names := make([]string, len(core.Loaders))
	for i, l := range core.Loaders {
		names[i] = l.String()
	}
	caption := func(name string) layout.FlexChild { return layout.Rigid(t.pixel(label, white, name)) }
	size := gtx.Constraints.Max
	layout.Inset{Top: 8, Left: 24, Bottom: 24}.Layout(gtx, width(500, func(gtx layout.Context) layout.Dimensions {
		return panel(gtx, pad(18, 22, func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Rigid(t.pixel(title, white, "New instance")),
				gap(10),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					hint := "Name"
					if f.version != "" {
						hint = f.instanceName()
					}
					return t.input(gtx, &f.name, nil, hint)
				}),
				gap(14),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return row(gtx, layout.Flexed(1, t.pixel(label, white, scene.All[f.scene].Name)),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.button(gtx, &f.shuffle, stone, &iconDice, "Shuffle")
						}))
				}),
				gap(6),
				layout.Rigid(f.worlds),
				gap(14),
				caption("Mod loader"),
				gap(6),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = 0
					return f.loader.layout(gtx, t, names...)
				}),
				gap(14),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return row(gtx,
						layout.Flexed(1, t.pixel(label, white, "Minecraft version")),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.checkbox(gtx, &f.snapshots, f.app.settings.Snapshots, "Show snapshots")
						}))
				}),
				gap(6),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.input(gtx, &f.filter, &iconSearch, "Find a version")
				}),
				gap(6),
				layout.Flexed(1, f.versions),
				gap(14),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return row(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.button(gtx, &f.cancel, stone, nil, "Cancel")
						}), gap(8),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if !f.ready() {
								gtx = gtx.Disabled()
							}
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return t.button(gtx, &f.submit, gold, nil, "Create instance")
						}))
				}),
			)
		}))
	}))
	return layout.Dimensions{Size: size}
}

// worlds draws one small picture per scene, all grown from the same seed.
func (f *createForm) worlds(gtx layout.Context) layout.Dimensions {
	space, n := gtx.Dp(6), len(f.scenes)
	side := (gtx.Constraints.Max.X - space*(n-1)) / n
	children := make([]layout.FlexChild, n)
	for i := range f.scenes {
		children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			c, size := &f.scenes[i], image.Pt(side, side)
			return c.layout(gtx, scene.All[i].Name, func(gtx layout.Context) layout.Dimensions {
				semantic.SelectedOp(i == f.scene).Add(gtx.Ops)
				fill(gtx, hollow, image.Rectangle{Max: size})
				if p := f.app.thumb(world{scene.All[i].ID, f.seed}, false); p != nil {
					cover(gtx, p.img, size)
				}
				edge, w := hollow, gtx.Dp(px)
				if i == f.scene {
					edge, w = gold, 2*w
				} else if c.Hovered() {
					edge = white
				}
				frame(gtx, edge, image.Rectangle{Max: size}, w)
				return layout.Dimensions{Size: size}
			})
		})
	}
	return layout.Flex{Gap: space}.Layout(gtx, children...)
}

func (f *createForm) versions(gtx layout.Context) layout.Dimensions {
	t := f.app.theme
	gtx.Constraints.Min = gtx.Constraints.Max
	switch {
	case len(f.manifest.Versions) == 0 && f.err != nil:
		return t.message(gtx, "The version list did not load", f.err.Error(), func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &f.retry, stone, nil, "Try again")
		})
	case len(f.manifest.Versions) == 0:
		return t.message(gtx, "Loading versions", "Asking Mojang for the current list.", nil)
	case len(f.shown) == 0:
		return t.message(gtx, "No version matches", "Check the number, or turn on snapshots to include test versions.", nil)
	}
	return t.list(gtx, &f.list, len(f.shown), func(gtx layout.Context, i int) layout.Dimensions {
		v := f.shown[i]
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return v.click.layout(gtx, v.ID, func(gtx layout.Context) layout.Dimensions {
			return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				r := image.Rectangle{Max: gtx.Constraints.Min}
				if v.ID == f.version {
					fill(gtx, stone, r)
					fill(gtx, gold, image.Rect(0, 0, gtx.Dp(2*px), r.Max.Y))
				} else if v.click.Hovered() {
					fill(gtx, pebble, r)
				}
				return layout.Dimensions{Size: r.Max}
			}, pad(6, 14, func(gtx layout.Context) layout.Dimensions {
				return row(gtx,
					layout.Flexed(1, t.text(body, medium, white, v.ID)),
					layout.Rigid(t.text(small, regular, mist, v.ReleaseTime.Format("2 Jan 2006"))))
			}))
		})
	})
}
