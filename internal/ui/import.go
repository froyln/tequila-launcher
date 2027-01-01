package ui

import (
	"context"
	"errors"
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/migrate"
	"github.com/froyln/tequila-launcher/internal/modrinth"
)

// imports is the page to bring instances over from other launchers.
type imports struct {
	places []string // folders to look in
	loaded bool
	list   []*oldInstance
	scroll widget.List
	search widget.Editor

	back, other, submit clickable
}

type oldInstance struct {
	migrate.Old
	size   int64 // or -1 until it is known
	chosen bool
	click  clickable
}

func (a *App) openImport() {
	a.imports = &imports{places: a.places()}
	a.imports.reload(a)
	a.goTo(pageImport)
}

// reload looks for instances, and then for how large they are.
func (p *imports) reload(a *App) {
	places := slices.Clone(p.places)
	a.async(func() func() {
		var items []*oldInstance
		for _, o := range migrate.Find(places) {
			items = append(items, &oldInstance{Old: o, size: -1})
		}
		return func() {
			if a.imports != p {
				return
			}
			p.list, p.loaded = items, true
			for _, it := range items {
				a.async(func() func() {
					n, err := it.Size(context.Background())
					return func() {
						if err == nil {
							it.size = n
						}
					}
				})
			}
		}
	})
}

func (p *imports) chosen() (list []*oldInstance) {
	for _, it := range p.list {
		if it.chosen {
			list = append(list, it)
		}
	}
	return list
}

func (p *imports) shown() (list []*oldInstance) {
	text := strings.ToLower(strings.TrimSpace(p.search.Text()))
	for _, it := range p.list {
		if strings.Contains(strings.ToLower(it.In.Name+"\n"+it.Launcher+"\n"+describe(it.In)), text) {
			list = append(list, it)
		}
	}
	return list
}

// pickFolder adds a folder that the user chooses.
func (p *imports) pickFolder(a *App) {
	if a.pickDir == nil || a.picking {
		return
	}
	a.picking = true
	a.async(func() func() {
		dir, err := a.pickDir()
		found := err == nil && len(migrate.Find([]string{dir})) > 0
		return func() {
			a.picking = false
			switch {
			case errors.Is(err, explorer.ErrUserDecline):
			case err != nil:
				a.fail(sentence(err))
			case !found:
				a.fail(lang.T("No instances of Prism Launcher, MultiMC or the Modrinth App are in that folder."))
			default:
				p.places = append([]string{dir}, p.places...)
				p.reload(a)
			}
		}
	})
}

func (p *imports) update(gtx layout.Context, a *App) {
	if p.back.Clicked(gtx) || pressed(gtx, key.NameEscape) != "" {
		a.goTo(pageLibrary)
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	if changed(gtx, &p.search) {
		p.scroll.Position = layout.Position{}
	}
	if p.other.Clicked(gtx) {
		p.pickFolder(a)
	}
	for _, it := range p.list {
		if it.click.Clicked(gtx) {
			it.chosen = !it.chosen
		}
	}
	if list := p.chosen(); p.submit.Clicked(gtx) && len(list) > 0 {
		var lacking []string
		for _, it := range list {
			if len(it.Lacks) > 0 {
				lacking = append(lacking, it.In.Name)
			}
		}
		if len(lacking) == 0 {
			a.importAll(list)
			return
		}
		a.offer(lang.T("Not everything in %s will work", listed(lacking)), lang.T("Tequila cannot start what is noted below the name yet, so mods that need it will not load. Worlds that use such mods can lose blocks and items if you open them. The originals stay as they are."),
			lang.T("Go back"), nil, lang.T("Import anyway"), func() { a.importAll(list) })
	}
}

// importAll copies instances, one after the other.
func (a *App) importAll(list []*oldInstance) {
	key := " import"
	if a.jobs[key] != nil {
		a.say(lang.T("An import is under way. Wait until it is done."))
		return
	}
	title := lang.Plural(len(list), "instance")
	if len(list) == 1 {
		title = list[0].In.Name
	}
	mb := a.settings.MemoryMB
	ctx, j := a.begin(key, title)
	j.copies = true
	a.goTo(pageLibrary)
	a.async(func() func() {
		defer j.cancel()
		var total int64
		var errs []string
		var last string
		for _, it := range list {
			n, _ := it.Size(ctx) // copying tells what is wrong
			total += n
		}
		j.Expect(total)
		for _, it := range list {
			in, err := migrate.Copy(ctx, a.dir, it.Old, modrinth.Client{}, mb, &j.Job)
			if ctx.Err() != nil {
				break
			}
			if err != nil {
				errs = append(errs, sentence(err))
				continue
			}
			last = in.ID
		}
		stopped := ctx.Err() != nil
		return func() {
			delete(a.jobs, key)
			a.library.reload(a)
			if last != "" {
				a.library.selected = last
			}
			switch {
			case len(errs) > 0:
				a.fail(strings.Join(errs[:min(len(errs), 3)], "\n"))
			case !stopped:
				a.say(lang.T("Imported %s. The first start downloads what Minecraft needs.", title))
			}
		}
	})
}

func (p *imports) layout(gtx layout.Context, a *App) layout.Dimensions {
	p.search.SingleLine = true
	p.update(gtx, a)
	t, n := a.theme, len(p.chosen())
	return layout.Inset{Top: 12, Left: 24, Right: 24, Bottom: 16}.Layout(gtx, width(1000, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return row(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.iconButtonAt(gtx, &p.back, &iconBack, lang.T("Back to instances"), layout.SW)
					}), gap(14),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return column(gtx, layout.Rigid(t.strong(heading, white, lang.T("Import instances"))),
							layout.Rigid(t.text(small, medium, mist, lang.T("They are copied, and the originals stay as they are. Close Minecraft first."))))
					}), gap(12),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.button(gtx, &p.other, stone, &iconFolder, lang.T("Another folder"))
					}), gap(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if n == 0 {
							return t.button(gtx.Disabled(), &p.submit, stone, &iconGet, lang.T("Import"))
						}
						return t.button(gtx, &p.submit, gold, &iconGet, lang.T("Import %s", lang.Plural(n, "instance")))
					}))
			}), gap(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(p.list) < 8 {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return t.input(gtx, &p.search, &iconSearch, lang.T("Search instances"))
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				list := p.shown()
				switch {
				case !p.loaded:
					return layout.Dimensions{Size: gtx.Constraints.Max}
				case len(p.list) == 0:
					return t.message(gtx, lang.T("No other launcher found"), lang.T("There are no instances where Prism Launcher, MultiMC and the Modrinth App usually keep them. Choose the folder of the launcher, or of one instance."), nil)
				case len(list) == 0:
					return t.message(gtx, lang.T("Nothing found"), lang.T("No instance has that name, launcher or version."), nil)
				}
				return t.list(gtx, &p.scroll, len(list), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Inset{Bottom: 6, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return p.line(gtx, a, list[i]) })
				})
			}))
	}))
}

func (p *imports) line(gtx layout.Context, a *App, it *oldInstance) layout.Dimensions {
	t := a.theme
	detail := describe(it.In)
	if it.Launcher != "" {
		detail = it.Launcher + ", " + detail
	}
	if line := playTime(it.In, gtx.Now); line != "" {
		detail += ", " + lang.Lower(line)
	}
	size := ""
	if it.size >= 0 {
		size = gigabytes(it.size)
	}
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return flat(gtx, obsidian) }, pad(9, 12, func(gtx layout.Context) layout.Dimensions {
		return row(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.tick(gtx, &it.click, it.chosen, lang.T("Import %s", it.In.Name))
			}), gap(12),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{layout.Rigid(t.strong(label, white, it.In.Name)), layout.Rigid(t.text(small, regular, mist, detail))}
				if len(it.Lacks) > 0 {
					children = append(children, layout.Rigid(t.text(small, regular, blush, lang.T("Uses %s, which Tequila cannot start yet", listed(it.Lacks)))))
				}
				return column(gtx, children...)
			}), gap(12),
			layout.Rigid(t.text(small, regular, mist, size)))
	}))
}
