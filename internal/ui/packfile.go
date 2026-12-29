package ui

import (
	"context"
	"errors"
	"os"

	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/curseforge"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// pickPack lets the user choose the file of a modpack, and makes an instance
// from it after a question.
func (a *App) pickPack() {
	if a.pick == nil || a.picking {
		return
	}
	a.picking = true
	a.async(func() func() {
		p, err := func() (p mods.PackFile, err error) {
			f, err := a.pick(".mrpack", ".zip")
			if err != nil {
				return p, err
			}
			defer f.Close()
			file, ok := f.(*os.File) // as on all systems with a desktop
			if !ok {
				return p, errors.New(lang.T("the file cannot be opened"))
			}
			return mods.ReadPackFile(file.Name())
		}()
		return func() {
			a.picking = false
			switch {
			case errors.Is(err, explorer.ErrUserDecline):
			case err != nil:
				a.fail(sentence(err))
			default:
				a.offerPack(p)
			}
		}
	})
}

func (a *App) offerPack(p mods.PackFile) {
	sources := a.sources()
	for _, s := range sources {
		if c, ok := s.(curseforge.Client); ok && c.Key == "" && p.Site == s.Name() {
			a.offer(lang.T("%s needs CurseForge", p.Title), lang.T("Its mods come from there, and CurseForge only answers programs that send a key. Add yours in Settings, under Discover, and choose the file again."),
				lang.T("Not now"), nil, lang.T("Open Settings"), func() { a.goTo(pageSettings) })
			return
		}
	}
	what := describe(core.Instance{GameVersion: p.Pack.GameVersion, Loader: core.Loader(p.Pack.Loader)})
	a.offer(lang.T("Install %s?", p.Title), lang.T("It is for %s and becomes a new instance. Mods can do anything on your computer, so only install files from people you trust.", what),
		lang.T("Not now"), nil, lang.T("Install"), func() {
			mb := a.settings.MemoryMB
			a.goTo(pageLibrary)
			a.makePack(packKey("file", p.Title), p.Title, nil, func(ctx context.Context, j *mods.Job) (core.Instance, []mods.Missing, error) {
				return a.getPackFile(ctx, a.dir, sources, p, mb, j)
			})
		})
}
