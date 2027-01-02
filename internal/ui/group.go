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
	groups, id := l.groups(a.settings.Groups), it.ID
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

// newGroup asks for the name of a new group, and puts an instance into it if
// there is one.
func (l *library) newGroup(a *App, it *instanceItem) {
	head, id := lang.T("New group"), ""
	if it != nil {
		head, id = lang.T("Group of %s", it.Name), it.ID
	}
	l.nameGroup(a, head, "", lang.T("Create group"), func(name string) {
		groups := l.groups(a.settings.Groups)
		if same := l.sameGroup(a, name); same != "" {
			name = same
		} else {
			a.settings.Groups = append(groups, name)
			a.saveSettings()
		}
		l.show = name
		l.setGroup(a, id, name)
	})
}

func (l *library) renameGroup(a *App, old string) {
	l.nameGroup(a, lang.T("Rename group"), old, lang.T("Rename"), func(name string) {
		if same := l.sameGroup(a, name); same != "" && same != old {
			a.fail(lang.T("There is already a group called %s.", same))
			return
		}
		replace := func(list []string) []string {
			list = slices.Clone(list)
			for i := range list {
				if list[i] == old {
					list[i] = name
				}
			}
			return list
		}
		a.settings.Groups = replace(l.groups(a.settings.Groups))
		a.settings.Collapsed = replace(a.settings.Collapsed)
		a.saveSettings()
		l.regroup(a, old, name)
	})
}

// deleteGroup removes a group and keeps its instances.
func (l *library) deleteGroup(a *App, name string) {
	do := func() {
		is := func(g string) bool { return g == name }
		a.settings.Groups = slices.DeleteFunc(l.groups(a.settings.Groups), is)
		a.settings.Collapsed = slices.DeleteFunc(slices.Clone(a.settings.Collapsed), is)
		a.saveSettings()
		l.regroup(a, name, "")
	}
	if !slices.ContainsFunc(l.items, func(it *instanceItem) bool { return it.Group == name }) {
		do()
		return
	}
	a.ask(lang.T("Delete the group %s?", name), lang.T("Its instances stay, without a group."), lang.T("Keep it"), lang.T("Delete group"), do)
}

// regroup moves all instances of a group to another one.
func (l *library) regroup(a *App, old, name string) {
	for _, it := range l.items {
		if it.Group == old {
			it.Group = name
			l.save(a, it)
		}
	}
	l.reload(a)
}

func (l *library) save(a *App, it *instanceItem) {
	if err := a.dir.SaveInstance(it.Instance); err != nil {
		a.fail(lang.T("Could not save %s. %s", it.Name, err.Error()))
	}
}

// sameGroup finds a group by its name. "mods" and "Mods" would look like a
// mistake beside each other.
func (l *library) sameGroup(a *App, name string) string {
	for _, g := range l.groups(a.settings.Groups) {
		if strings.EqualFold(g, name) {
			return g
		}
	}
	return ""
}

// nameGroup asks for the name of a group.
func (l *library) nameGroup(a *App, head, old, yes string, do func(name string)) {
	e, t, asked := &widget.Editor{SingleLine: true, Submit: true, MaxLen: 40}, a.theme, false
	e.SetText(old)
	e.SetCaret(e.Len(), 0) // typing replaces it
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
			do(name)
		}
		return width(420, func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Rigid(t.strongs(text.Start, 3, heading, white, head)),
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
								return t.button(gtx, &a.yes, gold, nil, yes)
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
	it.Group = name
	l.save(a, it)
	// In a closed group it would seem to be gone.
	if i := slices.Index(a.settings.Collapsed, name); i >= 0 {
		a.settings.Collapsed = slices.Delete(slices.Clone(a.settings.Collapsed), i, i+1)
		a.saveSettings()
	}
	l.reload(a)
}
