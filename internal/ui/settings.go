package ui

import "gioui.org/layout"

// prefs is the settings view.
type prefs struct {
	memory    stepper
	snapshots clickable
	moving    clickable
	folder    clickable
}

func (p *prefs) update(gtx layout.Context, a *App) {
	s := &a.settings
	save := false
	if mb := p.memory.update(gtx, s.MemoryMB); mb != s.MemoryMB {
		s.MemoryMB, save = mb, true
	}
	if p.snapshots.Clicked(gtx) {
		s.Snapshots, save = !s.Snapshots, true
	}
	if p.moving.Clicked(gtx) {
		s.Still, save = !s.Still, true
	}
	if save {
		a.saveSettings()
	}
	if p.folder.Clicked(gtx) {
		a.open(string(a.dir))
	}
}

func (p *prefs) layout(gtx layout.Context, a *App) layout.Dimensions {
	p.update(gtx, a)
	t := a.theme
	setting := func(name, detail string, control layout.Widget) layout.FlexChild {
		return layout.Rigid(pad(14, 0, func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return column(gtx,
						layout.Rigid(t.pixel(24, white, name)), gap(2),
						layout.Rigid(t.lines(0, body, regular, mist, detail)))
				}),
				gap(24), layout.Rigid(control))
		}))
	}
	size := gtx.Constraints.Max
	layout.Inset{Top: 14, Left: 32, Right: 32}.Layout(gtx, width(760, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.header(gtx, "Settings") }),
			gap(12),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return panel(gtx, pad(10, 24, func(gtx layout.Context) layout.Dimensions {
					return column(gtx,
						setting("Memory for new instances", "Instances you already have keep their own amount.", func(gtx layout.Context) layout.Dimensions {
							return p.memory.layout(gtx, t, a.settings.MemoryMB)
						}),
						setting("Snapshots", "Test versions of Minecraft. They can damage worlds, so keep backups.", func(gtx layout.Context) layout.Dimensions {
							return t.checkbox(gtx, &p.snapshots, a.settings.Snapshots, "Show snapshots")
						}),
						setting("Moving background", "The world shifts a little as you move the mouse.", func(gtx layout.Context) layout.Dimensions {
							return t.checkbox(gtx, &p.moving, !a.settings.Still, "Follow the mouse")
						}),
						setting("Data folder", string(a.dir), func(gtx layout.Context) layout.Dimensions {
							return t.button(gtx, &p.folder, stone, &iconFolder, "Open folder")
						}),
					)
				}))
			}),
		)
	}))
	return layout.Dimensions{Size: size}
}
