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
		return layout.Rigid(pad(14, 8, func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return column(gtx,
						layout.Rigid(t.text(body, medium, salt, name)), gap(2),
						layout.Rigid(t.lines(0, body, regular, ash, detail)))
				}),
				gap(24), layout.Rigid(control))
		}))
	}
	return layout.Inset{Top: 20, Left: 16, Right: 24}.Layout(gtx, width(680, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.header(gtx, "Settings") }),
			gap(12),
			setting("Memory for new instances", "Instances you already have keep their own amount.",
				func(gtx layout.Context) layout.Dimensions {
					return row(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if a.settings.MemoryMB <= core.MinMemory {
								gtx = gtx.Disabled()
							}
							return t.iconButton(gtx, &p.less, &iconMinus, "Less memory", true)
						}),
						layout.Rigid(width(76, func(gtx layout.Context) layout.Dimensions {
							return layout.Center.Layout(gtx, t.text(body, medium, salt, memory(a.settings.MemoryMB)))
						})),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if a.settings.MemoryMB >= core.MaxMemory {
								gtx = gtx.Disabled()
							}
							return t.iconButton(gtx, &p.more, &iconPlus, "More memory", true)
						}))
				}),
			setting("Snapshots", "Test versions of Minecraft. They can damage worlds, so keep backups.",
				func(gtx layout.Context) layout.Dimensions {
					return t.checkbox(gtx, &p.snapshots, a.settings.Snapshots, "Show snapshots")
				}),
			setting("Data folder", string(a.dir),
				func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &p.folder, plain, nil, "Open folder")
				}),
		)
	}))
}
