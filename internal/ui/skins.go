package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/mojang"
	"github.com/froyln/tequila-launcher/internal/skin"
)

// The parts of the skins page.
const (
	tabMine = iota
	tabPlayer
	tabCapes
)

// skins is the page with skins and capes. The chosen ones are worn by a player
// in the panel, who can be turned with the mouse.
type skins struct {
	tab    choice
	list   widget.List
	items  []*lookItem // the user's own skins
	loaded bool
	turn   int // of the last reload

	add, first clickable
	busy       bool

	player   widget.Editor
	get      clickable
	who      string // the player whose looks are below
	asked    bool   // the player from last time has been looked up
	past     []*lookItem
	capes    []*lookItem
	pastErr  error
	pastNote string
	lastID   int

	lookTurn int
	selected *lookItem // a skin
	cape     *lookItem // nil for none
	noCape   clickable

	base   *skin.Skin // of selected
	err    error
	worn   *skin.Cape // of cape
	model  *skin.Skin // both together
	yaw    float32    // degrees
	turned glide
	drag   struct{ _ byte } // event tag
	dragAt float32
	held   bool
	drawn  pose
	img    paint.ImageOp

	use, keep, folder, trash clickable
}

// lookItem is a skin or cape, either a file of the user's or one that a player
// has worn.
type lookItem struct {
	name  string
	note  string
	file  string // empty if it is not saved
	data  []byte // only if it is not saved
	id    int    // names its picture, see key
	click clickable

	slim *bool // the body it was worn with, if known
}

// key names the item's picture in the cache. File names would not do, as a new
// skin can get the name of one in the trash.
func (s *skins) key(it *lookItem) string {
	if it.id == 0 {
		s.lastID++
		it.id = s.lastID
	}
	return fmt.Sprint("look ", it.id)
}

// pose is everything the picture of the player depends on.
type pose struct {
	model  *skin.Skin
	yaw    float32
	size   image.Point
	smooth bool
}

// skinName turns a file name into something to read.
func skinName(file string) string {
	return strings.ReplaceAll(strings.TrimSuffix(file, filepath.Ext(file)), "-", " ")
}

// shows reports whether there is something for the panel.
func (s *skins) shows() bool { return s.selected != nil || s.tab.index == tabCapes }

func (s *skins) reload(a *App) {
	last := a.turn(&s.turn)
	a.async(func() func() {
		files, err := a.dir.ListSkins()
		return func() {
			if !last() {
				return
			}
			if err != nil {
				a.fail(lang.T("Your skins could not be listed. %s", err.Error()))
				return
			}
			items := make([]*lookItem, len(files))
			for i, f := range files {
				items[i] = &lookItem{file: f, name: skinName(f)}
				if j := slices.IndexFunc(s.items, func(it *lookItem) bool { return it.file == f }); j >= 0 {
					items[i] = s.items[j]
				}
			}
			s.items = items
			if s.selected != nil && s.selected.file != "" && !slices.Contains(files, s.selected.file) {
				s.selected = nil
			}
			if !s.loaded {
				s.loaded = true
				if it := s.saved(a.settings.Skin); it != nil {
					s.choose(a, it)
				}
				if a.settings.Cape != "" {
					s.chooseCape(a, &lookItem{file: a.settings.Cape, name: skinName(a.settings.Cape)})
					s.yaw = 25
				}
			}
		}
	})
}

// saved finds one of the user's skins by its file name.
func (s *skins) saved(file string) *lookItem {
	for _, it := range s.items {
		if it.file == file {
			return it
		}
	}
	return nil
}

func (it *lookItem) read(folder string) ([]byte, error) {
	if it.file == "" {
		return it.data, nil
	}
	return os.ReadFile(filepath.Join(folder, it.file))
}

// choose selects a skin and gives the player a twirl.
func (s *skins) choose(a *App, it *lookItem) {
	s.selected, s.yaw = it, 25
	s.turned.from(-150)
	a.async(func() func() {
		data, err := it.read(a.dir.Skins())
		var m *skin.Skin
		if err == nil {
			m, err = skin.Decode(data)
		}
		return func() {
			if s.selected == it {
				s.base, s.err = m, err
				s.dress()
			}
		}
	})
}

// chooseCape puts a cape on, or takes it off for nil, and shows the back.
func (s *skins) chooseCape(a *App, it *lookItem) {
	s.cape, s.yaw = it, 205
	s.turned.from(120)
	if it == nil {
		s.worn = nil
		s.dress()
		return
	}
	a.async(func() func() {
		data, err := it.read(a.dir.Capes())
		var c *skin.Cape
		if err == nil {
			c, err = skin.DecodeCape(data)
		}
		return func() {
			if s.cape != it {
				return
			}
			if s.worn = c; err != nil {
				s.cape = nil
				a.fail(lang.T("The cape could not be shown: %s.", err.Error()))
			}
			s.dress()
		}
	})
}

// dress puts skin and cape together.
func (s *skins) dress() {
	m := s.base
	if m == nil {
		m = skin.Blank()
	}
	worn := *m
	worn.Cape = s.worn
	s.model = &worn
}

// save checks a skin and adds it to the user's own.
func (s *skins) save(a *App, name string, load func() ([]byte, error), done func(it *lookItem)) {
	s.busy = true
	a.async(func() func() {
		data, err := load()
		if err == nil {
			_, err = skin.Decode(data)
		}
		file := ""
		if err == nil {
			file, err = a.dir.AddSkin(name, data)
		}
		return func() {
			s.busy = false
			if errors.Is(err, explorer.ErrUserDecline) {
				return
			}
			if err != nil {
				a.fail(lang.T("The skin was not added: %s.", err.Error()))
				return
			}
			it := s.saved(file)
			if it == nil {
				it = &lookItem{file: file, name: skinName(file)}
				s.items = append(s.items, it)
			}
			done(it)
		}
	})
}

// lookUp asks which skins and capes a player has worn.
func (s *skins) lookUp(a *App, player string) {
	if !mojang.ValidName(player) {
		a.fail(lang.T("A player name has up to 16 letters, digits and underscores."))
		return
	}
	s.busy, s.pastErr, s.pastNote = true, nil, ""
	last := a.turn(&s.lookTurn)
	fetchWorn, fetchPast := a.fetchWorn, a.fetchPast
	a.async(func() func() {
		var now mojang.Worn
		var nowErr error
		done := make(chan struct{})
		go func() {
			defer close(done)
			now, nowErr = fetchWorn(context.Background(), player)
		}()
		h, err := fetchPast(context.Background(), player)
		<-done
		var past, capes []*lookItem
		if nowErr == nil {
			past = append(past, &lookItem{name: player, note: lang.T("Worn now"), data: now.Skin, slim: &now.Slim})
		}
		for _, t := range h.Skins {
			if _, err := skin.Decode(t.PNG); err != nil || nowErr == nil && bytes.Equal(t.PNG, now.Skin) {
				continue
			}
			it := &lookItem{name: player, data: t.PNG}
			if !t.Since.IsZero() {
				it.note = lang.T("Since %s", lang.Date(t.Since.Local(), "2 Jan 2006"))
			}
			past = append(past, it)
		}
		wornNow, _ := skin.DecodeCape(now.Cape) // nil without one
		seen := false
		for _, t := range h.Capes {
			if c, err := skin.DecodeCape(t.PNG); err == nil {
				capes = append(capes, &lookItem{name: t.Name, note: t.About, data: t.PNG})
				seen = seen || wornNow != nil && c.SamePicture(wornNow)
			}
		}
		if nowErr == nil && wornNow != nil && !seen {
			capes = append([]*lookItem{{name: lang.T("Worn now"), data: now.Cape}}, capes...)
		}
		return func() {
			if !last() {
				return
			}
			s.busy, s.who = false, player
			s.past, s.capes = past, capes
			switch {
			case len(past)+len(capes) == 0:
				s.pastErr = nowErr
				return
			case err != nil:
				s.pastNote = lang.T("Only the current skin: %s", err.Error())
			}
			if a.settings.Player != player {
				a.settings.Player = player
				a.saveSettings()
			}
		}
	})
}

func (s *skins) update(gtx layout.Context, a *App) {
	if s.tab.update(gtx, 3) {
		s.list.Position = layout.Position{}
		if s.tab.index == tabMine && s.selected != nil {
			s.selected = s.saved(s.selected.file)
		}
		if s.model == nil {
			s.dress()
		}
		if s.tab.index == tabCapes {
			s.yaw = 205
		} else {
			s.yaw = 25
		}
	}
	if s.tab.index != tabMine && !s.asked {
		s.asked = true
		if name := a.settings.Player; name != "" {
			s.player.SetText(name)
			s.lookUp(a, name)
		}
	}
	if (s.add.Clicked(gtx) || s.first.Clicked(gtx)) && !s.busy && a.pick != nil {
		s.save(a, "skin", func() ([]byte, error) {
			f, err := a.pick(".png")
			if err != nil {
				return nil, err
			}
			defer f.Close()
			return io.ReadAll(io.LimitReader(f, 1<<20)) // a skin is a few kilobytes
		}, func(it *lookItem) { s.choose(a, it) })
	}
	s.player.SingleLine, s.player.Submit, s.player.MaxLen = true, true, 16
	fetch := s.get.Clicked(gtx)
	for {
		ev, ok := s.player.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			fetch = true
		}
	}
	if name := strings.TrimSpace(s.player.Text()); fetch && name != "" && !s.busy {
		s.lookUp(a, name)
	}
	for _, it := range slices.Concat(s.items, s.past) {
		if it.click.Clicked(gtx) {
			s.choose(a, it)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	for _, it := range s.capeList() {
		if it.click.Clicked(gtx) {
			s.chooseCape(a, it)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	if s.noCape.Clicked(gtx) {
		s.chooseCape(a, nil)
		gtx.Execute(op.InvalidateCmd{})
	}
	if s.tab.index == tabCapes {
		s.updateCape(gtx, a)
	} else if s.selected != nil {
		s.updateSkin(gtx, a)
	}
}

func (s *skins) updateSkin(gtx layout.Context, a *App) {
	it := s.selected
	wear := func(it *lookItem) {
		a.settings.UseSkin(it.file)
		a.saveSettings()
	}
	use, keep := s.use.Clicked(gtx), s.keep.Clicked(gtx)
	switch {
	case use && it.file != "":
		wear(it)
	case (use || keep) && !s.busy:
		s.save(a, it.name, func() ([]byte, error) { return it.data, nil }, func(mine *lookItem) {
			it.file = mine.file
			if use {
				wear(it)
			}
			a.say(lang.T("Added %s to your skins.", mine.name))
		})
	}
	if s.folder.Clicked(gtx) {
		a.open(a.dir.Skins())
	}
	if s.trash.Clicked(gtx) && it.file != "" {
		a.ask(lang.T("Move %s to the trash?", it.name), lang.T("You can put it back from the trash, which is in Settings under Files."),
			lang.T("Keep it"), lang.T("Move to trash"), func() {
				if err := a.dir.TrashFile(filepath.Join(a.dir.Skins(), it.file)); err != nil {
					a.fail(lang.T("Could not move the skin to the trash. %s", err.Error()))
					return
				}
				if a.settings.Skin == it.file {
					a.settings.Skin = ""
					a.saveSettings()
				}
				s.reload(a)
			})
	}
}

func (s *skins) updateCape(gtx layout.Context, a *App) {
	if !s.use.Clicked(gtx) {
		return
	}
	it := s.cape
	if it == nil {
		a.settings.Cape = ""
		a.saveSettings()
		return
	}
	if it.file == "" {
		file, err := a.dir.AddCape(it.name, it.data)
		if err != nil {
			a.fail(lang.T("The cape could not be saved. %s", err.Error()))
			return
		}
		it.file = file
	}
	a.settings.Cape = it.file
	a.saveSettings()
}

// capeList is the player's capes, and before them the one in use if it is not
// among those.
func (s *skins) capeList() []*lookItem {
	if s.cape != nil && !slices.Contains(s.capes, s.cape) &&
		!slices.ContainsFunc(s.capes, func(it *lookItem) bool { return it.name == s.cape.name }) {
		return append([]*lookItem{s.cape}, s.capes...)
	}
	return s.capes
}

func (s *skins) layout(gtx layout.Context, a *App) layout.Dimensions {
	s.update(gtx, a)
	t := a.theme
	return layout.Inset{Top: 12, Left: 24, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		ready := gtx
		if s.busy {
			ready = gtx.Disabled()
		}
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.tab.layout(gtx, t, lang.T("My skins"), lang.T("From a player"), lang.T("Capes"))
					}),
					layout.Flexed(1, layout.Spacer{}.Layout),
				}
				if s.tab.index == tabMine && len(s.items) > 0 {
					children = append(children, layout.Rigid(func(layout.Context) layout.Dimensions {
						return t.button(shrinkTo(ready), &s.add, gold, &iconPlus, lang.T("Add a skin"))
					}))
				}
				return row(gtx, append(children, gap(12))...)
			}),
			gap(12),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if s.tab.index == tabMine {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return column(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return row(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return t.input(gtx, &s.player, &iconPlayer, lang.T("Your player name, or someone else's"))
								}),
								gap(8),
								layout.Rigid(func(layout.Context) layout.Dimensions {
									return t.button(shrinkTo(ready), &s.get, stone, nil, lang.T("Look up"))
								}),
								gap(12))
						}),
						gap(6),
						layout.Rigid(t.text(small, medium, mist, lang.T("Asks Mojang and crafty.gg, which remembers what players have worn."))))
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return s.shelves(gtx, a) }))
	})
}

// shrinkTo lets a widget be smaller than the space it is given.
func shrinkTo(gtx layout.Context) layout.Context {
	gtx.Constraints.Min = image.Point{}
	return gtx
}

// shelf is some skins or capes below a heading.
type shelf struct {
	name  string
	cells []layout.Widget
}

func (s *skins) shelves(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	var list []shelf
	tiles := func(name string, items []*lookItem) {
		sh := shelf{name: name}
		for _, it := range items {
			sh.cells = append(sh.cells, func(gtx layout.Context) layout.Dimensions { return s.tile(gtx, a, it) })
		}
		if len(items) > 0 {
			list = append(list, sh)
		}
	}
	switch s.tab.index {
	case tabMine:
		if !s.loaded {
			return layout.Dimensions{Size: gtx.Constraints.Max}
		}
		if len(s.items) == 0 {
			return t.message(gtx, lang.T("No skins yet"), lang.T("Add a skin file from your computer, or look up a player to copy theirs."), func(gtx layout.Context) layout.Dimensions {
				return t.button(gtx, &s.first, gold, &iconPlus, lang.T("Choose a file"))
			})
		}
		var recent, rest []*lookItem
		for _, f := range a.settings.RecentSkins {
			if it := s.saved(f); it != nil {
				recent = append(recent, it)
			}
		}
		for _, it := range s.items {
			if !slices.Contains(recent, it) {
				rest = append(rest, it)
			}
		}
		tiles(lang.T("Used recently"), recent)
		tiles(lang.T("Other skins"), rest)
	case tabPlayer:
		switch {
		case s.busy:
			return t.message(gtx, lang.T("Looking"), lang.T("This usually takes a moment."), nil)
		case s.pastErr != nil:
			return t.message(gtx, lang.T("Nothing found for %s", s.who), s.pastErr.Error(), nil)
		case s.who == "":
			return t.message(gtx, lang.T("Whose skins?"), lang.T("Type your player name to see the skins you wore before. Nothing is saved until you choose to."), nil)
		}
		name := lang.T("Worn by %s", s.who)
		if s.pastNote != "" {
			name = s.pastNote
		}
		tiles(name, s.past)
	case tabCapes:
		sh := shelf{name: lang.T("Capes"), cells: []layout.Widget{func(gtx layout.Context) layout.Dimensions { return s.capeTile(gtx, a, nil) }}}
		if s.who != "" && len(s.capes) > 0 {
			sh.name = lang.T("Capes of %s", s.who)
		}
		for _, it := range s.capeList() {
			sh.cells = append(sh.cells, func(gtx layout.Context) layout.Dimensions { return s.capeTile(gtx, a, it) })
		}
		list = append(list, sh)
	}

	space := gtx.Dp(12)
	cols := max(gtx.Constraints.Max.X/(gtx.Dp(132)+space), 1)
	w := gtx.Constraints.Max.X/cols - space
	var rows []layout.Widget
	for _, sh := range list {
		rows = append(rows, pad(4, 0, t.strong(17, white, sh.name)))
		for some := range slices.Chunk(sh.cells, cols) {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					var children []layout.FlexChild
					for _, cell := range some {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
							return cell(gtx)
						}))
					}
					return layout.Flex{Gap: space}.Layout(gtx, children...)
				})
			})
		}
	}
	return t.list(gtx, &s.list, len(rows), func(gtx layout.Context, i int) layout.Dimensions { return rows[i](gtx) })
}

func (s *skins) tile(gtx layout.Context, a *App, it *lookItem) layout.Dimensions {
	note, c := it.note, mist
	if it.file != "" && it.file == a.settings.Skin {
		note, c = lang.T("In use"), gold
	}
	return a.lookTile(gtx, &it.click, it == s.selected, it.name, a.theme.text(small, medium, c, note), 1.5, func(gtx layout.Context, size image.Point) {
		p := a.local.get(s.key(it), false, func() (image.Image, error) {
			data, err := it.read(a.dir.Skins())
			if err != nil {
				return nil, err
			}
			m, err := skin.Decode(data)
			if err != nil {
				return nil, err
			}
			return m.Render(25*math.Pi/180, 200, 300, true), nil
		})
		if p != nil {
			cover(gtx, p.img, size)
		}
	})
}

func (s *skins) capeTile(gtx layout.Context, a *App, it *lookItem) layout.Dimensions {
	click, name, file := &s.noCape, lang.T("No cape"), ""
	if it != nil {
		click, name, file = &it.click, it.name, it.file
	}
	note := ""
	if file == a.settings.Cape && (it == nil || file != "") {
		note = lang.T("In use")
	}
	return a.lookTile(gtx, click, it == s.cape, name, a.theme.text(small, medium, gold, note), 1.2, func(gtx layout.Context, size image.Point) {
		if it == nil {
			side := gtx.Dp(36)
			defer op.Offset(size.Sub(image.Pt(side, side)).Div(2)).Push(gtx.Ops).Pop()
			iconClose.layout(36, stone)(gtx)
			return
		}
		p := a.local.get(s.key(it), false, func() (image.Image, error) {
			data, err := it.read(a.dir.Capes())
			if err != nil {
				return nil, err
			}
			c, err := skin.DecodeCape(data)
			if err != nil {
				return nil, err
			}
			return c.Picture(12), nil
		})
		if p != nil {
			in := image.Rectangle{Max: size}.Inset(gtx.Dp(14))
			contain(gtx, p.img, in)
		}
	})
}

// lookTile draws a skin or cape in a frame, with its name below.
func (a *App) lookTile(gtx layout.Context, c *clickable, chosen bool, name string, note layout.Widget, tall float32, art func(layout.Context, image.Point)) layout.Dimensions {
	return c.layout(gtx, name, func(gtx layout.Context) layout.Dimensions {
		semantic.SelectedOp(chosen).Add(gtx.Ops)
		w := gtx.Constraints.Max.X
		size := image.Pt(w, int(float32(w)*tall))
		box := image.Rect(0, 0, w, size.Y+gtx.Dp(50))
		face := obsidian
		if c.Hovered() || chosen {
			face = pebble
		}
		sheet(gtx, face, box)
		art(gtx, size)
		off := op.Offset(image.Pt(gtx.Dp(9), size.Y)).Push(gtx.Ops)
		gtx.Constraints = layout.Constraints{Max: image.Pt(w-gtx.Dp(18), gtx.Dp(50))}
		column(gtx, layout.Rigid(a.theme.strong(label, white, name)), layout.Rigid(note))
		off.Pop()
		if chosen {
			frame(gtx, gold, box)
		}
		return layout.Dimensions{Size: box.Max}
	})
}

// layoutPanel draws the player, over the picture the backdrop has put there.
func (s *skins) layoutPanel(gtx layout.Context, a *App) layout.Dimensions {
	t, size := a.theme, gtx.Constraints.Max
	if !s.shows() {
		return layout.Dimensions{}
	}
	size.Y = min(size.Y, gtx.Dp(520))
	gtx.Constraints = layout.Exact(size)
	s.player3D(gtx, image.Pt(size.X, size.Y-gtx.Dp(224)))

	name, about, button, can := lang.T("No cape"), "", lang.T("Use this cape"), true
	var rows []layout.FlexChild
	link := func(c *clickable, name string, ic *icon) {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.actionRow(gtx, c, action{name: name, icon: ic})
		}))
	}
	if s.tab.index == tabCapes {
		about = lang.T("Your account can only wear capes it has been given.")
		file := ""
		if s.cape != nil {
			name, about, file = s.cape.name, s.cape.note, s.cape.file
		} else {
			button = lang.T("Wear no cape")
		}
		can = file != a.settings.Cape || s.cape != nil && file == ""
	} else {
		it := s.selected
		name, about, button = it.name, lang.T("Classic arms"), lang.T("Use this skin")
		if s.base != nil && s.base.Slim {
			about = lang.T("Slim arms")
		}
		can = it.file == "" || it.file != a.settings.Skin
		if it.file == "" {
			link(&s.keep, lang.T("Save to my skins"), &iconPlus)
		} else {
			link(&s.folder, lang.T("Open folder"), &iconFolder)
			link(&s.trash, lang.T("Move to trash"), &iconTrash)
		}
		if s.err != nil {
			about, button, can = s.err.Error(), lang.T("Not usable"), false
		}
	}
	if !can && button != lang.T("Not usable") {
		button = lang.T("In use")
	}
	layout.S.Layout(gtx, pad(14, 14, func(gtx layout.Context) layout.Dimensions {
		return column(gtx, append([]layout.FlexChild{
			layout.Rigid(t.strong(18, white, name)),
			layout.Rigid(t.lines(3, small, medium, mist, about)),
			gap(12),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !can {
					gtx = gtx.Disabled()
				}
				return t.button(gtx, &s.use, gold, nil, button)
			}),
			gap(8),
			layout.Rigid(t.lines(2, small, medium, mist, lang.T("The game will show it once you can sign in here."))),
			gap(8),
		}, rows...)...)
	}))
	return layout.Dimensions{Size: size}
}

// player3D draws the player and lets the mouse turn them. The picture is only
// painted again when something about it changes.
func (s *skins) player3D(gtx layout.Context, size image.Point) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &s.drag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Drag:
			s.yaw += (e.Position.X - s.dragAt) * 0.7 / gtx.Metric.PxPerDp
			s.turned.from(s.yaw)
			s.dragAt = e.Position.X
		default:
			s.held, s.dragAt = e.Kind == pointer.Press, e.Position.X
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &s.drag)
	pointer.CursorGrab.Add(gtx.Ops)
	if s.model == nil || size.X < 1 || size.Y < 1 {
		return
	}
	yaw := s.turned.to(gtx, s.yaw, 7)
	// Beyond this height more pixels are not worth the time.
	h := min(size.Y, 560)
	want := pose{s.model, yaw, image.Pt(size.X*h/size.Y, h), !s.held && yaw == s.yaw}
	if want != s.drawn {
		s.drawn = want
		s.img = paint.NewImageOp(s.model.Render(float64(yaw)*math.Pi/180, want.size.X, want.size.Y, want.smooth))
	}
	cover(gtx, s.img, size)
	semantic.LabelOp(lang.T("Player, drag to turn")).Add(gtx.Ops)
}
