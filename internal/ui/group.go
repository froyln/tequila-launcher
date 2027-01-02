package ui

import (
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// chooseGroup opens a menu with all groups, or asks for the name of the first.
func (l *library) chooseGroup(a *App, it *instanceItem) {
	groups, id := l.groups(), it.ID
	if len(groups) == 0 {
		l.newGroup(a, it)
		return
	}
	names := append([]string{lang.T("New group"), lang.T("No group")}, groups...)
	a.pickFrom(names, 1+1+slices.Index(groups, it.Group), func(i int) {
		switch i {
		case 0:
			l.newGroup(a, it)
		case 1:
			l.setGroup(a, id, "")
		default:
			l.setGroup(a, id, groups[i-2])
		}
	})
}

// newGroup asks for the name of a group, which exists as long as an instance
// is in it.
func (l *library) newGroup(a *App, it *instanceItem) {
	e, t, id, asked := &widget.Editor{SingleLine: true, Submit: true, MaxLen: 40}, a.theme, it.ID, false
	a.showModal(func(gtx layout.Context) layout.Dimensions {
		if !asked {
			asked = true
			gtx.Execute(key.FocusCmd{Tag: e})
		}
		done := a.yes.Clicked(gtx)
		for {
			ev, ok := e.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				done = true
			}
		}
		name := strings.TrimSpace(e.Text())
		if a.no.Clicked(gtx) {
			a.modal = nil
		} else if done && name != "" {
			a.modal = nil
			gtx.Execute(op.InvalidateCmd{})
			l.setGroup(a, id, name)
		}
		return width(420, func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Rigid(t.strongs(text.Start, 3, heading, white, lang.T("Group of %s", it.Name))),
				gap(8),
				layout.Rigid(t.lines(0, body, regular, mist, lang.T("Instances with the same group stand under one heading."))),
				gap(14),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.input(gtx, e, nil, lang.T("Name of the group"))
				}),
				gap(20),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return row(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return t.button(gtx, &a.no, stone, nil, lang.T("Cancel"))
							}), gap(8),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if name == "" {
									gtx = gtx.Disabled()
								}
								return t.button(gtx, &a.yes, gold, nil, lang.T("Create group"))
							}))
					})
				}))
		})(gtx)
	})
}

// setGroup puts an instance into a group, or into none. The list may have been
// read again since the click.
func (l *library) setGroup(a *App, id, name string) {
	it := l.instance(id)
	if it == nil {
		return
	}
	// "mods" and "Mods" would look like a mistake beside each other.
	if i := slices.IndexFunc(l.groups(), func(g string) bool { return strings.EqualFold(g, name) }); i >= 0 {
		name = l.groups()[i]
	}
	it.Group = name
	if err := a.dir.SaveInstance(it.Instance); err != nil {
		a.fail(lang.T("Could not save %s. %s", it.Name, err.Error()))
	}
	// In a closed group it would seem to be gone.
	if i := slices.Index(a.settings.Collapsed, name); i >= 0 {
		a.settings.Collapsed = slices.Delete(slices.Clone(a.settings.Collapsed), i, i+1)
		a.saveSettings()
	}
	l.reload(a)
}
