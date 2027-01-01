package ui

// The themes page in Settings: what is installed, and what the community has.

import (
	"context"
	"errors"
	"image"
	"image/color"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/themes"
	"github.com/froyln/tequila-launcher/internal/web"
)

// themeFile is the ending of a theme in one file.
const themeFile = ".tequila-theme"

// storeAgain is how long the list of the store is kept.
const storeAgain = 10 * time.Minute

// gallery is the themes page.
type gallery struct {
	open      bool // it is on screen, and the files were read for that
	turn      int
	installed []themes.Theme
	broken    []string // what is wrong with folders that are left out

	offers  []themes.Offer
	asked   time.Time // when the store was asked last
	asking  bool
	loaded  bool
	failed  error
	getting map[string]bool // by ID

	cards                            map[string]*themeCard
	importing, create, visits, retry clickable
	menu                             [4]clickable
}

type themeCard struct {
	click, update, more clickable
	right               struct{ _ byte } // event tag for the right mouse button
}

func (g *gallery) card(key string) *themeCard {
	if g.cards == nil {
		g.cards, g.getting = map[string]*themeCard{}, map[string]bool{}
	}
	if g.cards[key] == nil {
		g.cards[key] = new(themeCard)
	}
	return g.cards[key]
}

// visit reads the themes again, as their authors may have changed them, and
// puts the one in use on anew.
func (g *gallery) visit(a *App) {
	g.open = true
	g.read(a)
	if !g.asking && time.Since(g.asked) > storeAgain {
		g.ask(a)
	}
}

func (g *gallery) read(a *App) {
	last, dir, id := a.turn(&g.turn), a.dir, a.settings.Theme
	a.async(func() func() {
		list := themes.List(dir)
		var broken []string
		folders, _ := os.ReadDir(themes.Dir(dir))
		for _, e := range folders {
			if _, err := themes.Load(dir, e.Name()); e.IsDir() && e.Name() != id && err != nil && !errors.Is(err, fs.ErrNotExist) {
				broken = append(broken, lang.T("The theme in the folder %s cannot be used. %s", e.Name(), sentence(err)))
			}
		}
		var active themes.Theme
		var err error
		if id != "" {
			active, err = themes.Load(dir, id)
		}
		return func() {
			if !last() {
				return
			}
			g.installed, g.broken = list, broken
			switch {
			case id == "" || id != a.settings.Theme:
			case err != nil:
				// What was read before stays on, so that the author sees it.
				a.fail(lang.T("The theme %s cannot be used. %s", id, sentence(err)))
			default:
				a.wearTheme(&active)
			}
		}
	})
}

func (g *gallery) ask(a *App) {
	g.asking, g.asked, g.failed = true, time.Now(), nil
	get := a.themeOffers
	a.async(func() func() {
		list, err := get(context.Background())
		return func() {
			var status *web.StatusError
			if errors.As(err, &status) && status.Code == http.StatusNotFound {
				list, err = nil, nil // there is no store yet
			}
			g.asking, g.loaded, g.failed = false, true, err
			if err == nil {
				g.offers = list
			} else {
				g.asked = time.Time{} // the next visit asks again
			}
		}
	})
}

// newer is what the store has of an installed theme, if that is later.
func (g *gallery) newer(t themes.Theme) (themes.Offer, bool) {
	for _, o := range g.offers {
		if o.ID == t.ID && o.Version > t.Version {
			return o, true
		}
	}
	return themes.Offer{}, false
}

// get downloads a theme of the store. With wear it is also put on.
func (g *gallery) get(a *App, o themes.Offer, wear bool) {
	if g.getting[o.ID] {
		return
	}
	g.getting[o.ID] = true
	dir, install := a.dir, a.getTheme
	a.async(func() func() {
		t, err := install(context.Background(), dir, o)
		return func() {
			delete(g.getting, o.ID)
			switch {
			case err != nil:
				a.fail(lang.T("The theme %s was not installed. %s", o.Name, sentence(err)))
				return
			case wear || a.settings.Theme == t.ID:
				a.wearTheme(&t)
			}
			g.read(a)
		}
	})
}

// apply puts an installed theme on, as it is on the disk now.
func (g *gallery) apply(a *App, id string) {
	t, err := themes.Load(a.dir, id)
	if err != nil {
		a.fail(lang.T("The theme %s cannot be used. %s", id, sentence(err)))
		return
	}
	a.wearTheme(&t)
}

// importTheme installs a theme from a file, after a question if it replaces one.
func (g *gallery) importTheme(a *App) {
	if a.pick == nil || a.picking {
		return
	}
	a.picking = true
	dir := a.dir
	a.async(func() func() {
		var t themes.Theme
		var there bool
		data, err := func() ([]byte, error) {
			f, err := a.pick(themeFile, ".zip")
			if err != nil {
				return nil, err
			}
			defer f.Close()
			return io.ReadAll(io.LimitReader(f, themes.MaxFile+1))
		}()
		if err == nil {
			t, err = themes.Peek(data)
		}
		if err == nil {
			_, missing := os.Stat(filepath.Join(themes.Dir(dir), t.ID, "theme.json"))
			there = missing == nil
		}
		install := func() {
			a.async(func() func() {
				t, err := themes.Import(dir, data)
				return func() {
					if err != nil {
						a.fail(lang.T("The theme was not imported. %s", sentence(err)))
						return
					}
					a.wearTheme(&t)
					g.read(a)
				}
			})
		}
		return func() {
			a.picking = false
			switch {
			case errors.Is(err, explorer.ErrUserDecline):
			case err != nil:
				a.fail(lang.T("The theme was not imported. %s", sentence(err)))
			case there:
				a.ask(lang.T("Replace %s?", t.Name), lang.T("A theme with the same ID is installed already. The one from the file takes its place."),
					lang.T("Keep it"), lang.T("Replace"), install)
			default:
				install()
			}
		}
	})
}

// makeTheme saves the look that is on as a new theme, and opens its folder for
// the user to change it.
func (g *gallery) makeTheme(a *App) {
	t := current()
	t.ID, t.Name = "my-theme", lang.T("My theme")
	for n := 2; ; n++ {
		if _, err := os.Lstat(filepath.Join(themes.Dir(a.dir), t.ID)); err != nil {
			break
		}
		t.ID, t.Name = "my-theme-"+strconv.Itoa(n), lang.T("My theme")+" "+strconv.Itoa(n)
	}
	s, dir := a.settings, a.dir
	t.Author = s.Account
	t.Layout = themes.Layout{Design: s.Design, Tabs: s.Tabs, Tiles: s.Tiles, Panel: s.Panel}
	var from themes.Theme
	if a.look != nil {
		from, t.Background, t.Opacity = *a.look, a.look.Background, a.look.Opacity
	}
	a.async(func() func() {
		var picture []byte
		if t.Background != nil {
			if picture, _ = themes.Picture(dir, from); picture == nil {
				t.Background = nil // it is gone
			}
		}
		made, err := themes.Save(dir, t, picture)
		return func() {
			if err != nil {
				a.fail(lang.T("The theme was not made. %s", sentence(err)))
				return
			}
			a.wearTheme(&made)
			g.read(a)
			a.open(filepath.Join(themes.Dir(a.dir), made.ID))
		}
	})
}

// share saves a theme in one file to give to others.
func (g *gallery) share(a *App, id string) {
	if a.saveAs == nil || a.picking {
		return
	}
	a.picking = true
	dir := a.dir
	a.async(func() func() {
		var name string
		err := func() error {
			t, err := themes.Load(dir, id)
			if err != nil {
				return err
			}
			var picture []byte
			if t.Background != nil {
				if picture, err = themes.Picture(dir, t); err != nil {
					return err
				}
			}
			data, err := themes.Export(t, picture)
			if err != nil {
				return err
			}
			f, err := a.saveAs(id + themeFile)
			if err != nil {
				return err
			}
			_, err = f.Write(data)
			if file, ok := f.(*os.File); ok {
				name = file.Name()
			}
			return errors.Join(err, f.Close())
		}()
		return func() {
			a.picking = false
			switch {
			case errors.Is(err, explorer.ErrUserDecline):
			case err != nil:
				a.fail(lang.T("The theme was not saved. %s", sentence(err)))
			default:
				a.say(lang.T("The theme is saved as %s.", filepath.Base(name)))
			}
		}
	})
}

func (g *gallery) remove(a *App, t themes.Theme) {
	a.ask(lang.T("Remove %s?", t.Name), lang.T("Its files are deleted. This cannot be undone."), lang.T("Keep it"), lang.T("Remove"), func() {
		if err := themes.Remove(a.dir, t.ID); err != nil {
			a.fail(lang.T("The theme could not be removed. %s", sentence(err)))
		}
		if a.settings.Theme == t.ID {
			a.wearTheme(nil)
		}
		g.read(a)
	})
}

// openMenu shows what can be done with an installed theme besides using it.
func (g *gallery) openMenu(a *App, t themes.Theme) {
	var do []action
	if o, ok := g.newer(t); ok {
		do = append(do, action{name: lang.T("Update"), icon: &iconGet, do: func() { g.get(a, o, false) }})
	}
	do = append(do,
		action{name: lang.T("Share as a file"), icon: &iconShare, do: func() { g.share(a, t.ID) }},
		action{name: lang.T("Open folder"), icon: &iconFolder, do: func() { a.open(filepath.Join(themes.Dir(a.dir), t.ID)) }},
		action{name: lang.T("Remove"), icon: &iconTrash, do: func() { g.remove(a, t) }})
	g.menu = [4]clickable{}
	a.showMenu(func(gtx layout.Context) layout.Dimensions {
		for i := range do {
			if g.menu[i].Clicked(gtx) {
				a.modal = nil
				do[i].do()
				gtx.Execute(op.InvalidateCmd{})
			}
		}
		return width(a.theme.fit(230), func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, len(do))
			for i := range do {
				children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.theme.actionRow(gtx, &g.menu[i], do[i])
				})
			}
			return column(gtx, children...)
		})(gtx)
	})
}

// update handles the clicks, before anything is drawn.
func (g *gallery) update(gtx layout.Context, a *App) {
	if g.importing.Clicked(gtx) {
		g.importTheme(a)
	}
	if g.create.Clicked(gtx) {
		g.makeTheme(a)
	}
	if g.visits.Clicked(gtx) {
		a.open(themes.Page)
	}
	if g.retry.Clicked(gtx) && !g.asking {
		g.ask(a)
	}
	if g.card("").click.Clicked(gtx) && a.settings.Theme != "" {
		a.wearTheme(nil)
		gtx.Execute(op.InvalidateCmd{})
	}
	have := map[string]bool{}
	for _, t := range g.installed {
		have[t.ID] = true
		c := g.card(t.ID)
		if o, ok := g.newer(t); c.update.Clicked(gtx) && ok {
			g.get(a, o, false)
		}
		if c.click.Clicked(gtx) {
			g.apply(a, t.ID)
			gtx.Execute(op.InvalidateCmd{})
		}
		if c.more.Clicked(gtx) {
			g.openMenu(a, t)
		}
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: &c.right, Kinds: pointer.Press})
			if !ok {
				break
			}
			if e, ok := ev.(pointer.Event); ok && e.Buttons == pointer.ButtonSecondary {
				g.openMenu(a, t)
			}
		}
	}
	for _, o := range g.offers {
		if !have[o.ID] && g.card("store "+o.ID).click.Clicked(gtx) {
			detail := o.Description
			if o.Author != "" {
				detail += "\n" + lang.T("by %s", o.Author)
			}
			a.offer(o.Name, detail, lang.T("Not now"), nil, lang.T("Install"), func() { g.get(a, o, true) })
		}
	}
}

// entry is one card of the page.
type entry struct {
	card   *themeCard
	theme  themes.Theme
	state  string
	active bool
	update bool
	more   bool // it has a menu
}

// rows are the parts of the page, below each other.
func (g *gallery) rows(a *App) []layout.Widget {
	if !g.open {
		g.visit(a)
	}
	t := a.theme
	// The own look keeps its colours while a theme is on.
	a.dress(nil)
	own := current()
	a.dress(a.look)
	own.Name = "Tequila"
	mine := []entry{{card: g.card(""), theme: own, state: lang.T("The own look"), active: a.look == nil}}
	have := map[string]bool{}
	for _, th := range g.installed {
		have[th.ID] = true
		e := entry{card: g.card(th.ID), theme: th, state: lang.T("Installed"), active: a.look != nil && a.look.ID == th.ID, more: true}
		if _, ok := g.newer(th); ok {
			e.state, e.update = lang.T("Update available"), true
		}
		if g.getting[th.ID] {
			e.state, e.update = lang.T("Downloading"), false
		}
		mine = append(mine, e)
	}
	var offered []entry
	for _, o := range g.offers {
		if have[o.ID] {
			continue
		}
		e := entry{card: g.card("store " + o.ID), theme: o.Theme, state: lang.T("Not installed")}
		if g.getting[o.ID] {
			e.state = lang.T("Downloading")
		}
		offered = append(offered, e)
	}
	words := func(head, detail string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return column(gtx, layout.Rigid(t.strong(label, white, head)), gap(2), layout.Rigid(t.lines(0, body, regular, mist, detail)))
		}
	}
	inset := func(w layout.Widget) layout.Widget { return pad(8, 20, w) }
	rows := []layout.Widget{
		inset(func(gtx layout.Context) layout.Dimensions {
			buttons := []layout.Widget{
				func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &g.importing, stone, &iconFolder, lang.T("Import"))
				},
				func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &g.create, stone, &iconPencil, lang.T("Make a theme"))
				},
				func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &g.visits, stone, &iconWorld, lang.T("Open the store page"))
				},
			}
			return wrap(gtx, buttons)
		}),
		inset(func(gtx layout.Context) layout.Dimensions { return g.grid(gtx, t, mine) }),
	}
	for _, s := range g.broken {
		rows = append(rows, inset(t.lines(0, body, regular, blush, s)))
	}
	rows = append(rows, inset(t.strong(heading, white, lang.T("From the community"))))
	switch {
	case g.asking && len(offered) == 0:
		rows = append(rows, inset(words(lang.T("Loading themes"), lang.T("Asking what the community has made."))))
	case g.failed != nil:
		rows = append(rows, inset(func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Rigid(words(lang.T("The store did not answer"), sentence(g.failed))), gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = 0
					return t.button(gtx, &g.retry, stone, nil, lang.T("Try again"))
				}))
		}))
	case g.loaded && len(g.offers) == 0:
		rows = append(rows, inset(words(lang.T("No themes yet"), lang.T("Nobody has shared one. Yours could be the first."))))
	case g.loaded && len(offered) == 0:
		rows = append(rows, inset(words(lang.T("You have them all"), lang.T("Every theme of the community is installed."))))
	}
	if len(offered) > 0 {
		rows = append(rows, inset(func(gtx layout.Context) layout.Dimensions { return g.grid(gtx, t, offered) }))
	}
	return rows
}

// wrap puts buttons beside each other, on more lines if there is no room.
func wrap(gtx layout.Context, buttons []layout.Widget) layout.Dimensions {
	space := gtx.Dp(8)
	var at, size image.Point
	tall := 0
	for _, w := range buttons {
		one := gtx
		one.Constraints.Min = image.Point{}
		m := op.Record(gtx.Ops)
		d := w(one)
		call := m.Stop()
		if at.X > 0 && at.X+d.Size.X > gtx.Constraints.Max.X {
			at, tall = image.Pt(0, at.Y+tall+space), 0
		}
		off := op.Offset(at).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
		at.X, tall = at.X+d.Size.X+space, max(tall, d.Size.Y)
		size = image.Pt(max(size.X, at.X-space), at.Y+tall)
	}
	return layout.Dimensions{Size: size}
}

// grid shows cards in equal columns.
func (g *gallery) grid(gtx layout.Context, t *theme, list []entry) layout.Dimensions {
	space := gtx.Dp(12)
	cols := max((gtx.Constraints.Max.X+space)/(gtx.Dp(180)+space), 1)
	w := (gtx.Constraints.Max.X - space*(cols-1)) / cols
	var rows []layout.FlexChild
	for at := 0; at < len(list); at += cols {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var cells []layout.FlexChild
			for _, e := range list[at:min(at+cols, len(list))] {
				cells = append(cells, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
					return e.layout(gtx, t)
				}))
			}
			return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Gap: space}.Layout(gtx, cells...)
			})
		}))
	}
	return column(gtx, rows...)
}

func (e entry) layout(gtx layout.Context, t *theme) layout.Dimensions {
	name := lang.T("Theme %s", e.theme.Name)
	face := func(gtx layout.Context) layout.Dimensions {
		return e.card.click.layout(gtx, name, func(gtx layout.Context) layout.Dimensions {
			semantic.SelectedOp(e.active).Add(gtx.Ops)
			w, edge := gtx.Constraints.Max.X, gtx.Dp(8)
			view := image.Pt(w-2*edge, (w-2*edge)*5/8)
			m := op.Record(gtx.Ops)
			off := op.Offset(image.Pt(edge, edge)).Push(gtx.Ops)
			miniature(gtx, e.theme, view)
			off.Pop()
			off = op.Offset(image.Pt(edge, view.Y+edge+gtx.Dp(6))).Push(gtx.Ops)
			inner := gtx
			inner.Constraints = layout.Constraints{Max: image.Pt(view.X, gtx.Constraints.Max.Y)}
			by := ""
			if e.theme.Author != "" {
				by = lang.T("by %s", e.theme.Author)
			}
			fg := mist
			if e.active {
				fg = white
			}
			state := e.state
			if e.active && !e.update {
				state = lang.T("In use")
			}
			d := column(inner,
				layout.Rigid(t.strong(label, white, e.theme.Name)),
				layout.Rigid(t.text(small, regular, mist, by)),
				layout.Rigid(t.text(small, medium, fg, state)))
			off.Pop()
			content := m.Stop()
			box := image.Rect(0, 0, w, view.Y+d.Size.Y+2*edge+gtx.Dp(8))
			face := obsidian
			if e.card.click.Hovered() {
				face = pebble
			}
			sheet(gtx, face, box)
			content.Add(gtx.Ops)
			if e.active {
				frame(gtx, gold, box)
			} else {
				hairline(gtx, alpha(mist, 0x30), box)
			}
			defer clip.Rect(box).Push(gtx.Ops).Pop()
			event.Op(gtx.Ops, &e.card.right)
			return layout.Dimensions{Size: box.Max}
		})
	}
	// The menu also opens without a right-click, for keyboards and touch.
	card := func(gtx layout.Context) layout.Dimensions {
		if !e.more {
			return face(gtx)
		}
		return layout.Stack{Alignment: layout.SE}.Layout(gtx, layout.Stacked(face), layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			return layout.UniformInset(4).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return e.card.more.block(gtx, lang.T("More for %s", e.theme.Name), color.NRGBA{}, 5, 9, t.strong(label, white, "…"))
			})
		}))
	}
	if !e.update {
		return card(gtx)
	}
	return column(gtx, layout.Rigid(card), gap(6), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return e.card.update.block(gtx, lang.T("Update %s", e.theme.Name), gold, 7, 12, t.strong(label, umber, lang.T("Update")))
	}))
}

// miniature draws a little launcher in the colours and shapes of a theme.
func miniature(gtx layout.Context, t themes.Theme, size image.Point) {
	c := t.Colors
	unit := float32(size.X) / 160 // it is laid out on 160 by 100
	at := func(x0, y0, x1, y1 float32) image.Rectangle {
		return image.Rect(int(x0*unit), int(y0*unit), int(x1*unit), int(y1*unit))
	}
	card, control := min(dp(gtx, t.Corners.Cards/2), int(12*unit)), min(dp(gtx, t.Corners.Controls/2), int(6*unit))
	box := func(col themes.Color, r image.Rectangle, round int) {
		fillRound(gtx, col, r, min(round, r.Dx()/2, r.Dy()/2))
	}
	button := func(face themes.Color, words themes.Color, r image.Rectangle, main bool) {
		round := min(control, r.Dy()/2)
		switch {
		case t.Buttons == "outline" && !main:
			stroke(gtx, rgbaOf(c.Text, 0xa0), r, round)
			words = c.Text
		case t.Buttons == "raised":
			box(face, r, round)
			bevel(gtx, r, round, false)
		default:
			box(face, r, round)
		}
		mid := (r.Min.Y + r.Max.Y) / 2
		h := max(int(2*unit), 1)
		box(words, image.Rect(r.Min.X+r.Dx()/4, mid-h/2, r.Max.X-r.Dx()/4, mid+h-h/2), 0)
	}
	whole := image.Rectangle{Max: size}
	defer outline(clip.UniformRRect(whole, card)).Push(gtx.Ops).Pop()
	box(c.Window, whole, 0)
	// The navigation, where the theme would like it.
	var x0, y0, x1 float32 = 0, 0, 160
	switch t.Layout.Tabs {
	case "left", "right":
		side := at(0, 0, 36, 100)
		if x0 = 36; t.Layout.Tabs == "right" {
			side, x0, x1 = at(124, 0, 160, 100), 0, 124
		}
		box(c.Panel, side, 0)
		for i := range 4 {
			col := c.Muted
			if i == 0 {
				col = c.Accent
			}
			y := float32(10 + 11*i)
			box(col, image.Rect(side.Min.X+int(6*unit), int(y*unit), side.Max.X-int(8*unit), int((y+3)*unit)), control)
		}
	default:
		for i := range 4 {
			col := c.Muted
			if i == 0 {
				col = c.Accent
			}
			x := float32(10 + 30*i)
			box(col, at(x, 6, x+20, 10), control)
		}
		y0 = 14
	}
	w := (x1 - x0 - 24) / 2
	for i := range 2 {
		x := x0 + 8 + float32(i)*(w+8)
		r := at(x, y0+8, x+w, y0+58)
		box(c.Panel, r, card)
		box(c.Field, at(x+5, y0+13, x+w-5, y0+36), control)
		box(c.Text, at(x+5, y0+41, x+w*3/4, y0+45), 0)
		box(c.Muted, at(x+5, y0+49, x+w/2, y0+52), 0)
		if i == 0 {
			stroke(gtx, rgbaOf(c.Accent, 0xff), r, card)
		}
	}
	button(c.Accent, c.OnAccent, at(x1-56, 78, x1-8, 92), true)
	button(c.Button, c.Text, at(x1-108, 78, x1-62, 92), false)
}
