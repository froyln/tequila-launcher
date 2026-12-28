package ui

import (
	"image"
	"strconv"

	"gioui.org/layout"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/core"
)

// library shows the user's instances as cards or rows, with details of the
// selected one beside them.
type library struct {
	items    []*instanceItem
	selected string // instance ID
	loaded   bool

	list                widget.List
	asGrid, asList      clickable
	create, createFirst clickable
	folder, trash       clickable
	closePanel          clickable
	confirm, keep       clickable
}

type instanceItem struct {
	core.Instance
	click clickable
	tile  paint.ImageOp
}

// reload reads the instances from disk again.
func (l *library) reload(a *App) {
	a.async(func() func() {
		list, err := a.dir.ListInstances()
		items := make([]*instanceItem, len(list))
		for i, in := range list {
			items[i] = &instanceItem{Instance: in, tile: newTile(in.ID)}
		}
		return func() {
			l.items, l.loaded = items, true
			if err != nil {
				a.fail(err.Error())
			}
		}
	})
}

func (l *library) current() *instanceItem {
	for _, it := range l.items {
		if it.ID == l.selected {
			return it
		}
	}
	return nil
}

func (l *library) update(gtx layout.Context, a *App) {
	if grid := l.asGrid.Clicked(gtx); grid || l.asList.Clicked(gtx) {
		a.settings.ListView = !grid
		a.saveSettings()
	}
	if l.create.Clicked(gtx) || l.createFirst.Clicked(gtx) {
		openCreate(a)
	}
	for _, it := range l.items {
		if it.click.Clicked(gtx) {
			l.selected = it.ID
		}
	}
	if l.closePanel.Clicked(gtx) {
		l.selected = ""
	}
	if it := l.current(); it != nil {
		if l.folder.Clicked(gtx) {
			a.open(a.dir.GameDir(it.ID))
		}
		if l.trash.Clicked(gtx) {
			a.modal = func(gtx layout.Context) layout.Dimensions { return l.confirmTrash(gtx, a, it) }
		}
	}
}

func (l *library) layout(gtx layout.Context, a *App) layout.Dimensions {
	l.update(gtx, a)
	t := a.theme
	children := []layout.FlexChild{
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 20, Left: 16, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return column(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(l.items) == 0 {
							return a.header(gtx, "Library")
						}
						return a.header(gtx, "Library",
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return t.iconButton(gtx, &l.asGrid, &iconLibrary, "Show as tiles", !a.settings.ListView)
							}), gap(4),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return t.iconButton(gtx, &l.asList, &iconList, "Show as list", a.settings.ListView)
							}), gap(12),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return t.button(gtx, &l.create, primary, &iconPlus, "New instance")
							}), gap(12))
					}),
					gap(16),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						switch {
						case !l.loaded:
							return layout.Dimensions{Size: gtx.Constraints.Max}
						case len(l.items) == 0:
							return t.message(gtx, "Set up your first instance",
								"An instance is a separate copy of Minecraft with its own version, mods and worlds. Make as many as you like.",
								func(gtx layout.Context) layout.Dimensions {
									return t.button(gtx, &l.createFirst, primary, &iconPlus, "New instance")
								})
						case a.settings.ListView:
							return l.rows(gtx, a)
						}
						return l.grid(gtx, a)
					}),
				)
			})
		}),
	}
	if it := l.current(); it != nil {
		children = append(children, a.sidePanel(272, func(gtx layout.Context) layout.Dimensions {
			return l.details(gtx, a, it)
		}))
	}
	return layout.Flex{}.Layout(gtx, children...)
}

func describe(in core.Instance) string {
	if in.Loader == core.Vanilla {
		return "Minecraft " + in.GameVersion
	}
	return in.Loader.String() + " " + in.GameVersion
}

func (l *library) grid(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	const border = unit.Dp(8)
	// Tiles are drawn with whole pixels, so their width sets the column width.
	tile := gtx.Dp(144) / tileSize * tileSize
	cell := tile + 2*gtx.Dp(border)
	space := gtx.Dp(4)
	avail := gtx.Constraints.Max.X - gtx.Dp(12) // scrollbar
	cols := max((avail+space)/(cell+space), 1)
	return t.list(gtx, &l.list, (len(l.items)+cols-1)/cols, func(gtx layout.Context, r int) layout.Dimensions {
		children := make([]layout.FlexChild, 0, cols)
		for _, it := range l.items[r*cols : min((r+1)*cols, len(l.items))] {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints = layout.Exact(image.Pt(cell, gtx.Constraints.Max.Y))
				gtx.Constraints.Min.Y = 0
				return it.click.layout(gtx, it.Name, radius, func(gtx layout.Context) layout.Dimensions {
					bg := agave
					if it.ID == l.selected {
						bg = leaf
					} else if it.click.Hovered() {
						bg = field
					}
					return surface(gtx, bg, radius, func(gtx layout.Context) layout.Dimensions {
						return layout.UniformInset(border).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return column(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return drawTile(gtx, it.tile, tile) }),
								gap(8),
								layout.Rigid(t.text(body, semibold, salt, it.Name)),
								layout.Rigid(t.text(small, regular, ash, describe(it.Instance))),
							)
						})
					})
				})
			}))
		}
		return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Gap: space}.Layout(gtx, children...)
		})
	})
}

func (l *library) rows(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	return t.list(gtx, &l.list, len(l.items), func(gtx layout.Context, i int) layout.Dimensions {
		it := l.items[i]
		return t.listRow(gtx, &it.click, it.Name, it.ID == l.selected, func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return drawTile(gtx, it.tile, gtx.Dp(32)) }),
				gap(12),
				layout.Flexed(1, t.text(body, semibold, salt, it.Name)),
				gap(12),
				layout.Rigid(width(170, t.text(body, regular, ash, describe(it.Instance)))),
			)
		})
	})
}

// listRow draws one full-width clickable row.
func (t *theme) listRow(gtx layout.Context, c *clickable, label string, selected bool, w layout.Widget) layout.Dimensions {
	bg := agave
	if selected {
		bg = leaf
	} else if c.Hovered() {
		bg = field
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return c.layout(gtx, label, radius, func(gtx layout.Context) layout.Dimensions {
		return surface(gtx, bg, radius, pad(8, 8, w))
	})
}

func (l *library) details(gtx layout.Context, a *App, it *instanceItem) layout.Dimensions {
	t := a.theme
	fact := func(name, value string) layout.FlexChild {
		return layout.Rigid(pad(3, 0, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(width(92, t.text(body, regular, ash, name))),
				layout.Flexed(1, t.text(body, regular, salt, value)))
		}))
	}
	full := func(c *clickable, k buttonKind, label string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return t.button(gtx, c, k, nil, label)
		})
	}
	return column(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Spacing: layout.SpaceBetween}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return drawTile(gtx, it.tile, gtx.Dp(80)) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.iconButton(gtx, &l.closePanel, &iconClose, "Close details", false)
				}))
		}),
		gap(14),
		layout.Rigid(t.lines(3, heading, semibold, salt, it.Name)),
		gap(10),
		fact("Minecraft", it.GameVersion),
		fact("Mod loader", it.Loader.String()),
		fact("Memory", memory(it.MemoryMB)),
		fact("Created", it.Created.Local().Format("2 Jan 2006")),
		gap(18),
		full(&l.folder, plain, "Open game folder"),
		gap(8),
		full(&l.trash, danger, "Move to trash"),
		gap(18),
		layout.Rigid(t.lines(0, small, regular, ash, "This version of the launcher cannot start the game yet.")),
	)
}

func memory(mb int) string {
	return strconv.FormatFloat(float64(mb)/1024, 'f', -1, 64) + " GB"
}

func (l *library) confirmTrash(gtx layout.Context, a *App, it *instanceItem) layout.Dimensions {
	if l.keep.Clicked(gtx) {
		a.modal = nil
	}
	if l.confirm.Clicked(gtx) {
		a.modal = nil
		a.async(func() func() {
			_, err := a.dir.DeleteInstance(it.ID)
			return func() {
				if err != nil {
					a.fail("Could not move " + it.Name + " to the trash. " + err.Error())
					return
				}
				a.say("Moved " + it.Name + " to the trash folder.")
				l.reload(a)
			}
		})
	}
	return a.dialog(gtx, "Move "+it.Name+" to the trash?",
		"Its worlds, mods and settings go with it. You can still get them back from the trash folder in the launcher's data folder.",
		&l.keep, "Keep it", &l.confirm, "Move to trash")
}

// dialog draws a question with two answers.
func (a *App) dialog(gtx layout.Context, head, detail string, no *clickable, noText string, yes *clickable, yesText string) layout.Dimensions {
	t := a.theme
	return width(400, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(t.lines(3, heading, semibold, salt, head)),
			gap(8),
			layout.Rigid(t.lines(0, body, regular, ash, detail)),
			gap(20),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return row(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, no, plain, nil, noText) }),
						gap(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, yes, danger, nil, yesText) }))
				})
			}),
		)
	})(gtx)
}
