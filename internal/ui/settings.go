package ui

import (
	"image"
	"slices"

	"gioui.org/layout"
	"gioui.org/widget"
)

// prefs is the settings view.
type prefs struct {
	memory    stepper
	snapshots clickable
	moving    clickable
	folder    clickable
	animate   clickable
	panel     choice
	tabs      choice
	tiles     choice
	list      widget.List
}

// option is a setting with a few named values.
type option struct {
	name, detail string
	choice       *choice
	value        *string
	values       []string
	names        []string
}

func (p *prefs) options(a *App) []option {
	s := &a.settings
	return []option{
		{"Details panel", "Where the selected instance and its actions go. When hidden, use a right-click.",
			&p.panel, &s.Panel, []string{"left", "right", "hidden"}, []string{"Left", "Right", "Hidden"}},
		{"Navigation", "Where the tabs go.",
			&p.tabs, &s.Tabs, []string{"left", "top", "right"}, []string{"Left", "Top", "Right"}},
		{"Instance size", "Smaller ones show more at once.",
			&p.tiles, &s.Tiles, []string{"small", "medium", "large"}, []string{"Small", "Medium", "Large"}},
	}
}

func (p *prefs) update(gtx layout.Context, a *App) {
	s := &a.settings
	save := false
	if mb := p.memory.update(gtx, s.MemoryMB); mb != s.MemoryMB {
		s.MemoryMB, save = mb, true
	}
	for _, o := range p.options(a) {
		// Another part of the interface may have changed it.
		o.choice.index = max(slices.Index(o.values, *o.value), 0)
		if o.choice.update(gtx, len(o.values)) {
			*o.value, save = o.values[o.choice.index], true
		}
	}
	if p.animate.Clicked(gtx) {
		s.Calm, save = !s.Calm, true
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
	var rows []layout.Widget
	setting := func(name, detail string, control layout.Widget) {
		rows = append(rows, pad(11, 24, func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return column(gtx,
						layout.Rigid(t.pixel(24, white, name)), gap(2),
						layout.Rigid(t.lines(0, body, regular, mist, detail)))
				}),
				gap(24), layout.Rigid(control))
		}))
	}
	for _, o := range p.options(a) {
		setting(o.name, o.detail, func(gtx layout.Context) layout.Dimensions { return o.choice.layout(gtx, t, o.names...) })
	}
	setting("Animations", "Short movements when you click. They stop by themselves.", func(gtx layout.Context) layout.Dimensions {
		return t.checkbox(gtx, &p.animate, !a.settings.Calm, "Animate")
	})
	setting("Moving background", "The world shifts a little as you move the mouse.", func(gtx layout.Context) layout.Dimensions {
		return t.checkbox(gtx, &p.moving, !a.settings.Still, "Follow the mouse")
	})
	setting("Memory for new instances", "Instances you already have keep their own amount.", func(gtx layout.Context) layout.Dimensions {
		return p.memory.layout(gtx, t, a.settings.MemoryMB)
	})
	setting("Snapshots", "Test versions of Minecraft. They can damage worlds, so keep backups.", func(gtx layout.Context) layout.Dimensions {
		return t.checkbox(gtx, &p.snapshots, a.settings.Snapshots, "Show snapshots")
	})
	setting("Data folder", string(a.dir), func(gtx layout.Context) layout.Dimensions {
		return t.button(gtx, &p.folder, stone, &iconFolder, "Open folder")
	})
	size := gtx.Constraints.Max
	gtx.Constraints.Min = image.Point{}
	layout.Inset{Top: 14, Left: 24, Right: 24, Bottom: 20}.Layout(gtx, width(800, func(gtx layout.Context) layout.Dimensions {
		return panel(gtx, func(gtx layout.Context) layout.Dimensions {
			return t.list(gtx, &p.list, len(rows), func(gtx layout.Context, i int) layout.Dimensions { return rows[i](gtx) })
		})
	}))
	return layout.Dimensions{Size: size}
}
