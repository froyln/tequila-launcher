package ui

import (
	"context"
	"path/filepath"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/mojang"
)

// createForm is the dialog for making a new instance.
type createForm struct {
	app       *App
	name      widget.Editor
	filter    widget.Editor
	loader    choice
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
	f := &createForm{app: a}
	f.name.SingleLine, f.name.MaxLen = true, 80
	f.filter.SingleLine = true
	f.load()
	a.modal = f.layout
}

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
	if f.cancel.Clicked(gtx) {
		a.modal = nil
	}
	if f.submit.Clicked(gtx) && f.ready() {
		f.saving = true
		in := core.Instance{
			Name:        f.instanceName(),
			GameVersion: f.version,
			Loader:      core.Loaders[f.loader.index],
			MemoryMB:    a.settings.MemoryMB,
		}
		a.async(func() func() {
			in, err := a.dir.CreateInstance(in)
			return func() {
				a.modal = nil
				if err != nil {
					a.fail("Could not create " + in.Name + ". " + err.Error())
					return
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
	field := func(name string, w layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return column(gtx, layout.Rigid(t.text(body, medium, salt, name)), gap(6), layout.Rigid(w), gap(16))
		})
	}
	labels := make([]string, len(core.Loaders))
	for i, l := range core.Loaders {
		labels[i] = l.String()
	}
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(600))
	return width(480, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(t.text(heading, semibold, salt, "New instance")),
			gap(16),
			field("Name", func(gtx layout.Context) layout.Dimensions {
				hint := "Name"
				if f.version != "" {
					hint = f.instanceName()
				}
				return t.input(gtx, &f.name, nil, hint)
			}),
			field("Mod loader", func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = 0
				return f.loader.layout(gtx, t, labels...)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return row(gtx,
					layout.Flexed(1, t.text(body, medium, salt, "Minecraft version")),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.checkbox(gtx, &f.snapshots, f.app.settings.Snapshots, "Show snapshots")
					}))
			}),
			gap(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.input(gtx, &f.filter, &iconSearch, "Find a version")
			}),
			gap(8),
			layout.Flexed(1, f.versions),
			gap(16),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return row(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.button(gtx, &f.cancel, plain, nil, "Cancel")
						}), gap(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !f.ready() {
								gtx = gtx.Disabled()
							}
							return t.button(gtx, &f.submit, primary, nil, "Create instance")
						}))
				})
			}),
		)
	})(gtx)
}

func (f *createForm) versions(gtx layout.Context) layout.Dimensions {
	t := f.app.theme
	gtx.Constraints.Min = gtx.Constraints.Max
	switch {
	case len(f.manifest.Versions) == 0 && f.err != nil:
		return t.message(gtx, "The version list did not load", f.err.Error(), func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &f.retry, plain, nil, "Try again")
		})
	case len(f.manifest.Versions) == 0:
		return t.message(gtx, "Loading versions", "Asking Mojang for the current list.", nil)
	case len(f.shown) == 0:
		return t.message(gtx, "No version matches", "Check the number, or turn on snapshots to include test versions.", nil)
	}
	return t.list(gtx, &f.list, len(f.shown), func(gtx layout.Context, i int) layout.Dimensions {
		v := f.shown[i]
		return t.listRow(gtx, &v.click, v.ID, v.ID == f.version, func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Flexed(1, t.text(body, medium, salt, v.ID)),
				layout.Rigid(t.text(small, regular, ash, v.ReleaseTime.Format("2 Jan 2006"))))
		})
	})
}
