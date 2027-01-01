package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/launch"
	"github.com/froyln/tequila-launcher/internal/modrinth"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// exports is the page to make a modpack from an instance.
type exports struct {
	it            *instanceItem
	parts         []*exportPart
	loaded        bool
	list          widget.List
	name, version widget.Editor

	back, submit clickable
}

type exportPart struct {
	mods.Part
	chosen bool
	click  clickable
}

func (a *App) openExport(it *instanceItem) {
	if a.active(it.ID) != nil { // its files could be half saved
		a.say(lang.T("%s is in use. Stop it first.", it.Name))
		return
	}
	if a.occupied(&it.Instance) {
		return
	}
	if !mods.CanExport(it.Loader) {
		a.offer(lang.T("%s cannot become a modpack", it.Name), lang.T("Modpacks can name Fabric, Forge, NeoForge and Quilt, but not %s. Whoever installs it would get a game without its mods.", it.Loader.String()), lang.T("Close"), nil, lang.T("Open its folder"), func() { a.open(a.dir.GameDir(it.ID)) })
		return
	}
	p := &exports{it: it}
	p.name.SingleLine, p.version.SingleLine = true, true
	p.name.SetText(it.Name)
	p.version.SetText("1.0.0")
	a.exports = p
	a.async(func() func() {
		list, err := mods.Parts(a.dir, it.ID)
		return func() {
			if err != nil {
				a.fail(lang.T("The files of %s could not be read. %s", it.Name, sentence(err)))
			}
			for _, part := range list {
				p.parts = append(p.parts, &exportPart{Part: part, chosen: part.Shared()})
			}
			p.loaded = true
		}
	})
	a.goTo(pageExport)
}

// about explains the parts that are not clear from their names.
var about = map[string]string{
	"resourcepacks": "Resource packs", "shaderpacks": "Shaders", "config": "Settings of the mods",
	"options.txt": "Your own settings, such as keys and sound", "saves": "Your worlds", "backups": "Backups of your worlds", "screenshots": "Your screenshots",
	"servers.dat": "Your list of servers", "logs": "What the game wrote down while it ran", "crash-reports": "What the game wrote down when it crashed",
	"usercache.json": "Names of players you met",
}

func (p *exports) chosen() (names []string, bytes int64) {
	for _, part := range p.parts {
		if part.chosen {
			names = append(names, part.Name)
			bytes += part.Bytes
		}
	}
	return names, bytes
}

func (p *exports) update(gtx layout.Context, a *App) {
	if p.back.Clicked(gtx) || pressed(gtx, key.NameEscape) != "" {
		a.goTo(pageLibrary)
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	for _, part := range p.parts {
		if part.click.Clicked(gtx) {
			part.chosen = !part.chosen
		}
	}
	if names, _ := p.chosen(); p.submit.Clicked(gtx) && len(names) > 0 {
		p.save(a, mods.Export{Instance: p.it.Instance, Parts: names,
			Name: textOr(&p.name, p.it.Name), Version: textOr(&p.version, "1.0.0")})
	}
}

func textOr(e *widget.Editor, other string) string {
	if s := strings.TrimSpace(e.Text()); s != "" {
		return s
	}
	return other
}

// save asks where to put the modpack, and makes it.
func (p *exports) save(a *App, e mods.Export) {
	if a.saveAs == nil || a.picking {
		return
	}
	a.picking = true
	a.async(func() func() {
		f, err := a.saveAs(mods.PackFileName(e.Name, e.Version))
		return func() {
			a.picking = false
			out, ok := f.(*os.File) // as on all systems with a desktop
			switch {
			case errors.Is(err, explorer.ErrUserDecline):
			case err != nil:
				a.fail(sentence(err))
			case !ok:
				a.fail(lang.T("The file cannot be written."))
			case a.active(e.Instance.ID) != nil || a.occupied(&e.Instance):
				// It was started while the question was open.
				discard(out)
				a.fail(lang.T("%s is in use. Stop it first.", e.Instance.Name))
			default:
				a.export(e, out)
			}
		}
	})
}

func discard(f *os.File) error { return errors.Join(f.Close(), os.Remove(f.Name())) }

func (a *App) export(e mods.Export, out *os.File) {
	key := jobKey(e.Instance.ID, "", "export")
	ctx, j := a.begin(key, e.Name)
	j.exports = true
	a.goTo(pageLibrary)
	a.async(func() func() {
		defer j.cancel()
		inside, err := func() ([]string, error) {
			number := e.Instance.LoaderVersion
			if number == "" && e.Instance.Loader != core.Vanilla {
				var err error
				if _, number, err = a.loaderVersions(ctx, e.Instance.Loader, e.Instance.GameVersion); err != nil {
					return nil, err
				}
			}
			e.LoaderVersion = launch.ShortNumber(e.Instance.GameVersion, number)
			return a.makeExport(ctx, a.dir, modrinth.Client{}, e, out, &j.Job)
		}()
		name := out.Name()
		if err != nil {
			_ = discard(out) // half a modpack is of no use
		} else if err = out.Close(); err == nil {
			name = withEnding(name)
		}
		return func() {
			delete(a.jobs, key)
			switch {
			case errors.Is(err, context.Canceled):
			case err != nil:
				a.fail(lang.T("The modpack could not be made. %s", sentence(err)))
			default:
				a.exported(e.Name, name, inside)
			}
		}
	})
}

// withEnding adds the ending of modpacks if the player has left it out, as
// other launchers would not list the file.
func withEnding(name string) string {
	const ending = ".mrpack"
	if strings.EqualFold(filepath.Ext(name), ending) {
		return name
	}
	if _, err := os.Lstat(name + ending); err == nil || os.Rename(name, name+ending) != nil {
		return name
	}
	return name + ending
}

func (a *App) exported(title, file string, inside []string) {
	detail := lang.T("It is saved as %s. Tequila, the Modrinth App and Prism Launcher can install it.", filepath.Base(file))
	if len(inside) > 0 {
		detail += lang.T(" Modrinth does not have %s, so the pack has a copy inside. Ask the authors before you publish it.", listed(inside))
	}
	a.offer(lang.T("%s is ready", title), detail, lang.T("Close"), nil, lang.T("Open folder"), func() { a.open(filepath.Dir(file)) })
}

func (p *exports) layout(gtx layout.Context, a *App) layout.Dimensions {
	p.update(gtx, a)
	t := a.theme
	names, bytes := p.chosen()
	return layout.Inset{Top: 12, Left: 24, Right: 24, Bottom: 16}.Layout(gtx, width(1000, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return row(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.iconButtonAt(gtx, &p.back, &iconBack, lang.T("Back to instances"), layout.SW)
					}), gap(14),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return column(gtx, layout.Rigid(t.strong(heading, white, lang.T("Export %s", p.it.Name))),
							layout.Rigid(t.text(small, medium, mist, lang.T("Makes a modpack that others can install. The instance stays as it is."))))
					}), gap(12),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(names) == 0 || a.picking {
							return t.button(gtx.Disabled(), &p.submit, stone, &iconShare, lang.T("Export modpack"))
						}
						return t.button(gtx, &p.submit, gold, &iconShare, lang.T("Export modpack"))
					}))
			}), gap(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return row(gtx,
					layout.Flexed(0.7, func(gtx layout.Context) layout.Dimensions {
						return column(gtx, layout.Rigid(t.text(small, medium, mist, lang.T("Name"))), gap(4),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.input(gtx, &p.name, nil, p.it.Name) }))
					}), gap(8),
					layout.Flexed(0.3, func(gtx layout.Context) layout.Dimensions {
						return column(gtx, layout.Rigid(t.text(small, medium, mist, lang.T("Version"))), gap(4),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.input(gtx, &p.version, nil, "1.0.0") }))
					}))
			}), gap(16),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				line := lang.T("What goes in")
				if bytes > 0 {
					line += lang.T(", %s. Mods from Modrinth become links, so the file gets much smaller.", gigabytes(bytes))
				}
				return t.text(small, medium, mist, line)(gtx)
			}), gap(8),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				switch {
				case !p.loaded:
					return layout.Dimensions{Size: gtx.Constraints.Max}
				case len(p.parts) == 0:
					return t.message(gtx, lang.T("Nothing to export yet"), lang.T("This instance has no mods, packs or settings. Add some first, or start it once."), nil)
				}
				return t.list(gtx, &p.list, len(p.parts), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Inset{Bottom: 6, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return p.parts[i].layout(gtx, t) })
				})
			}))
	}))
}

func (p *exportPart) layout(gtx layout.Context, t *theme) layout.Dimensions {
	detail := ""
	if text := about[p.Name]; text != "" {
		detail = lang.T(text)
	}
	if p.Folder {
		if detail != "" {
			detail += ", "
		}
		detail += lang.Lower(lang.Plural(p.Files, "file"))
	}
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return flat(gtx, obsidian) }, pad(9, 12, func(gtx layout.Context) layout.Dimensions {
		return row(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.tick(gtx, &p.click, p.chosen, lang.T("Include %s", p.Name))
			}), gap(12),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{layout.Rigid(t.strong(label, white, p.Name))}
				if detail != "" {
					children = append(children, layout.Rigid(t.text(small, regular, mist, detail)))
				}
				return column(gtx, children...)
			}), gap(12),
			layout.Rigid(t.text(small, regular, mist, gigabytes(p.Bytes))))
	}))
}
