package ui

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// lookEvery is how often the folder for downloads is read while the player is
// asked for files.
var lookEvery = 2 * time.Second

// awaited is the dialog that asks for files which only a web page may offer,
// and takes them once they are downloaded. It only looks while it is open.
type awaited struct {
	head   func(left int) string
	files  []mods.Missing
	left   []mods.Missing
	finder mods.Finder
	last   time.Time
	err    error
	// look returns what is still missing, and done runs when nothing is.
	look func(context.Context, *mods.Finder) ([]mods.Missing, error)
	done func()

	scroll           widget.List
	pages            []clickable
	folder, all, end clickable
}

func (a *App) downloads() string { return cmp.Or(a.settings.Downloads, core.Downloads()) }

func (a *App) await(w *awaited) {
	w.left, w.pages = slices.Clone(w.files), make([]clickable, len(w.files))
	w.finder.Folder = a.downloads()
	a.showModal(func(gtx layout.Context) layout.Dimensions { return w.layout(gtx, a) })
	a.awaited = w
	w.watch(a)
}

// watch looks once, and again after a while if the dialog is still open.
func (w *awaited) watch(a *App) {
	finder, wait := w.finder, lookEvery-time.Since(w.last)
	a.async(func() func() {
		time.Sleep(wait)
		left, err := w.look(context.Background(), &finder)
		return func() {
			fewer := len(left) < len(w.left)
			w.left, w.err, w.last = left, err, time.Now()
			if fewer {
				a.contents.reload(a)
			}
			if a.awaited != w || a.modal == nil {
				return
			}
			if finder.Folder == w.finder.Folder {
				w.finder = finder
			}
			if len(left) == 0 && !slices.ContainsFunc(w.files, byHand) {
				a.modal = nil
				w.done()
				return
			}
			w.watch(a)
		}
	})
}

// byHand reports whether nobody can tell what the file is or where it goes.
func byHand(m mods.Missing) bool { return m.Path == "" && !m.Findable() }

// pickFolder lets the player say where their browser puts files.
func (w *awaited) pickFolder(a *App) {
	if a.pickDir == nil || a.picking {
		return
	}
	a.picking = true
	a.async(func() func() {
		dir, err := a.pickDir()
		return func() {
			a.picking = false
			switch {
			case errors.Is(err, explorer.ErrUserDecline):
			case err != nil:
				a.fail(sentence(err))
			default:
				a.settings.Downloads, w.finder.Folder = dir, dir
				a.saveSettings()
			}
		}
	})
}

func (w *awaited) layout(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	if w.end.Clicked(gtx) {
		a.modal = nil
	}
	if w.folder.Clicked(gtx) {
		w.pickFolder(a)
	}
	if w.all.Clicked(gtx) {
		n := 0
		for _, m := range w.files {
			if m.Page != "" && (byHand(m) || slices.Contains(w.left, m)) && n < 10 { // more tabs at once would be a nuisance
				a.open(m.Page)
				n++
			}
		}
	}
	for i, m := range w.files {
		if w.pages[i].Clicked(gtx) {
			a.open(m.Page)
		}
	}
	return width(520, func(gtx layout.Context) layout.Dimensions {
		note := layout.Rigid(t.text(small, regular, mist, lang.T("Looking in %s", w.finder.Folder)))
		if w.err != nil {
			note = layout.Rigid(t.lines(3, small, regular, blush, sentence(w.err)))
		}
		return column(gtx,
			layout.Rigid(t.strongs(text.Start, 3, heading, white, w.head(len(w.left)))),
			gap(8),
			layout.Rigid(t.lines(0, body, regular, mist, lang.T("Some authors only allow downloads from their web page. Download it there, and Tequila puts a copy from your folder for downloads in place by itself."))),
			gap(14),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(260))
				return t.list(gtx, &w.scroll, len(w.files), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Inset{Bottom: 6, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return w.line(gtx, a, i) })
				})
			}),
			gap(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return row(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return column(gtx, note) }), gap(12),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.button(gtx, &w.folder, stone, &iconFolder, lang.T("Another folder"))
					}))
			}),
			gap(20),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return row(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, &w.end, stone, nil, lang.T("Later")) }), gap(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.button(gtx, &w.all, gold, nil, lang.T("Open pages"))
						}))
				})
			}))
	})(gtx)
}

func (w *awaited) line(gtx layout.Context, a *App, i int) layout.Dimensions {
	t, m := a.theme, w.files[i]
	mark, face, detail := &iconGet, mist, lang.T("Not downloaded yet")
	switch {
	case byHand(m):
		detail = lang.T("Put this one where it belongs yourself")
	case !slices.Contains(w.left, m):
		mark, face, detail = &iconCheck, gold, lang.T("Found")
	case !m.Findable():
		detail = lang.T("Put it into the instance yourself, as %s", m.Path)
	default:
		detail += ", " + megabytes(m.Size)
	}
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return flat(gtx, obsidian) }, pad(9, 12, func(gtx layout.Context) layout.Dimensions {
		return row(gtx,
			layout.Rigid(mark.layout(18, face)), gap(10),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return column(gtx, layout.Rigid(t.strong(label, white, m.Title)), layout.Rigid(t.text(small, regular, mist, detail)))
			}), gap(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if m.Page == "" {
					return layout.Dimensions{}
				}
				return w.pages[i].block(gtx, lang.T("Page of %s", m.Title), stone, 8, 16, t.strong(label, white, lang.T("Page")))
			}))
	}))
}

// showMissing asks for the files that a modpack could not bring.
func (a *App) showMissing(in core.Instance, list []mods.Missing) {
	rest := 0
	for _, m := range list {
		if byHand(m) {
			rest++
		}
	}
	a.await(&awaited{
		files: list,
		head:  func(left int) string { return lang.T("%s lacks %s", in.Name, lang.Plural(max(left+rest, 1), "file")) },
		look: func(ctx context.Context, f *mods.Finder) ([]mods.Missing, error) {
			return mods.FillIn(ctx, a.dir, in.ID, f)
		},
		done: func() { a.say(lang.T("%s has all its files now.", in.Name)) },
	})
}

// fetch asks for files that a site may not send, and goes on once they are
// there. The map says where those are that were found before.
func (a *App) fetch(page *mods.WebOnly, local map[string]string, then func(local map[string]string)) {
	var names []string
	for _, m := range page.Files {
		names = append(names, m.Title)
	}
	have := map[string]string{}
	maps.Copy(have, local)
	a.await(&awaited{
		files: page.Files,
		head:  func(int) string { return lang.T("Get %s from the web", listed(names)) },
		look: func(ctx context.Context, f *mods.Finder) ([]mods.Missing, error) {
			found, err := f.Find(ctx, page.Files)
			maps.Copy(have, found)
			return slices.DeleteFunc(slices.Clone(page.Files), func(m mods.Missing) bool { return found[strings.ToLower(m.SHA1)] != "" }), err
		},
		done: func() { then(have) },
	})
}
