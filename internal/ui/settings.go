package ui

import (
	"gioui.org/layout"

	"github.com/froyln/tequila-launcher/internal/core"
)

const memoryStep = 512

// prefs is the settings view.
type prefs struct {
	less, more clickable
	snapshots  clickable
	moving     clickable
	folder     clickable
}

func (p *prefs) update(gtx layout.Context, a *App) {
	s := a.settings
	if p.less.Clicked(gtx) {
		s.MemoryMB = max(s.MemoryMB-memoryStep, core.MinMemory)
	}
	if p.more.Clicked(gtx) {
		s.MemoryMB = min(s.MemoryMB+memoryStep, core.MaxMemory)
	}
	if p.snapshots.Clicked(gtx) {
		s.Snapshots = !s.Snapshots
	}
	if p.moving.Clicked(gtx) {
		s.Still = !s.Still
	}
	if s != a.settings {
		a.settings = s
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
							return p.stepper(gtx, a)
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

func (p *prefs) stepper(gtx layout.Context, a *App) layout.Dimensions {
	t, mb := a.theme, a.settings.MemoryMB
	step := func(c *clickable, ic *icon, name string, on bool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !on {
				gtx = gtx.Disabled()
			}
			return t.iconButton(gtx, c, ic, name)
		})
	}
	return row(gtx,
		step(&p.less, &iconMinus, "Less memory", mb > core.MinMemory),
		layout.Rigid(width(92, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, t.pixel(24, white, memory(mb)))
		})),
		step(&p.more, &iconPlus, "More memory", mb < core.MaxMemory))
}
