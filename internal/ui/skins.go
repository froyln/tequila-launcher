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

	"github.com/froyln/tequila-launcher/internal/auth"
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

	// What Mojang says about the active account, and the look of wardOf.
	owner    string // the account that was last asked about
	wardOf   string // the one that the following belong to
	wardTurn int
	wardBusy bool
	wardErr  error
	own      []*lookItem // its capes
	wornSkin *skin.Skin  // nil if not known
	wornFile string      // the user's skin that looks like wornSkin
	again    clickable

	lookTurn int
	wearing  bool // a skin or cape is being sent
	slim     bool // the body of the player in the panel
	bodySet  bool // the user has chosen it
	body     choice
	back     choice // what is worn there, the cape or its elytra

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

	// For a cape of the account.
	cape string // its ID
	worn bool
	pix  *skin.Cape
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

// visit shows the page anew, and asks again what may have changed since.
func (s *skins) visit(a *App) {
	s.owner, s.asked = "", false
	s.reload(a)
}

// fetchOwn asks Mojang what the active account wears and owns.
func (s *skins) fetchOwn(a *App) {
	id := a.settings.AccountID
	last := a.turn(&s.wardTurn)
	if s.wardOf != id {
		s.wardOf, s.own, s.wornSkin, s.wornFile = id, nil, nil, ""
	}
	s.wardBusy, s.wardErr = id != "", nil
	if id == "" {
		return
	}
	session, fetch := a.sessionFor(), a.fetchWardrobe
	a.async(func() func() {
		ctx := context.Background()
		got, keep, _, err := session(ctx, nil)
		var w mojang.Wardrobe
		if err == nil {
			w, err = fetch(ctx, got.Token)
		}
		var worn *skin.Skin
		file := ""
		var capes []*lookItem
		if err == nil {
			if m, e := skin.Decode(w.Skin); e == nil {
				m.Slim, worn = w.Slim, m
				files, _ := a.dir.ListSkins() // the page tells what is wrong with it
				for _, f := range files {
					data, e := os.ReadFile(filepath.Join(a.dir.Skins(), f))
					if e != nil {
						continue
					}
					if mine, e := skin.Decode(data); e == nil && mine.SamePicture(m) {
						file = f
						break
					}
				}
			}
			for _, c := range w.Capes {
				if pix, e := skin.DecodeCape(c.PNG); e == nil {
					capes = append(capes, &lookItem{name: c.Name, data: c.PNG, cape: c.ID, worn: c.Worn, pix: pix})
				}
			}
		}
		return func() {
			keep()
			if !last() || a.settings.AccountID != id {
				return
			}
			s.wardBusy, s.wardErr = false, err
			if err != nil {
				return
			}
			for i, c := range capes { // the old ones have their pictures already
				for _, old := range s.own {
					if old.cape == c.cape && bytes.Equal(old.data, c.data) {
						old.name, old.worn = c.name, c.worn
						capes[i] = old
					}
				}
			}
			s.own, s.wornSkin, s.wornFile = capes, worn, file
			if worn != nil {
				a.setHead(id, worn)
			}
			if it := s.selected; it != nil && s.base != nil && !s.bodySet {
				s.slim = s.bodyFor(a, it, s.base)
				s.dress()
			}
		}
	})
}

// bodyFor finds which body to show a skin on: the one the user chose for it,
// the one it was seen on, or else the one its picture is drawn for.
func (s *skins) bodyFor(a *App, it *lookItem, m *skin.Skin) bool {
	if slim, ok := a.settings.SlimSkins[it.file]; ok && it.file != "" {
		return slim
	}
	if it.slim != nil {
		return *it.slim
	}
	if s.wornSkin != nil && m.SamePicture(s.wornSkin) {
		return s.wornSkin.Slim
	}
	return m.Slim
}

// rememberBody keeps the body chosen for one of the user's skins.
func rememberBody(a *App, file string, slim bool) {
	if a.settings.SlimSkins == nil {
		a.settings.SlimSkins = map[string]bool{}
	}
	a.settings.SlimSkins[file] = slim
}

// skinInUse reports whether the selected skin is worn as it is shown.
func (s *skins) skinInUse(a *App) bool {
	if s.base == nil {
		return false
	}
	if a.settings.AccountID != "" {
		return s.wornSkin != nil && s.base.SamePicture(s.wornSkin) && s.slim == s.wornSkin.Slim
	}
	used := s.base.Slim
	if a.settings.SkinSlim != nil {
		used = *a.settings.SkinSlim
	}
	return s.selected.file != "" && s.selected.file == a.settings.Skin && s.slim == used
}

// ownCape finds the cape of the account that looks like the one shown.
func (s *skins) ownCape() *lookItem {
	if s.worn == nil || s.cape == nil {
		return nil
	}
	for _, it := range s.own {
		if it.pix.SamePicture(s.worn) {
			return it
		}
	}
	return nil
}

// wornCape is the cape that the account has on, or nil.
func (s *skins) wornCape() *lookItem {
	if i := slices.IndexFunc(s.own, func(it *lookItem) bool { return it.worn }); i >= 0 {
		return s.own[i]
	}
	return nil
}

// send changes what the account looks like, which everybody sees. It is only
// for a click of the user's. done runs if it worked.
func (s *skins) send(a *App, failed string, send func(ctx context.Context, token string) error, done func(same bool)) {
	s.wearing = true
	id, session := a.settings.AccountID, a.sessionFor()
	a.async(func() func() {
		ctx := context.Background()
		got, keep, _, err := session(ctx, nil)
		if err == nil {
			err = send(ctx, got.Token)
		}
		return func() {
			keep()
			s.wearing = false
			if err != nil {
				a.fail(fmt.Sprintf(failed, sentence(err)))
				return
			}
			done(s.wardOf == id)
			s.owner = "" // ask again what is worn now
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
	s.selected, s.yaw, s.bodySet = it, 25, false
	s.turned.from(-150)
	a.async(func() func() {
		data, err := it.read(a.dir.Skins())
		var m *skin.Skin
		if err == nil {
			m, err = skin.Decode(data)
		}
		return func() {
			if s.selected == it {
				if s.base, s.err = m, err; m != nil {
					s.slim = s.bodyFor(a, it, m)
				}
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
	worn.Elytra = s.back.index == 1 && s.worn != nil && s.worn.HasElytra()
	if s.base != nil {
		worn.Slim = s.slim
	}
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
	again := s.again.Clicked(gtx)
	if again && errors.Is(s.wardErr, auth.ErrExpired) { // asking again would not help
		again = false
		a.signIn(func() { s.owner = "" })
	}
	if again || s.owner != a.settings.AccountID {
		s.owner = a.settings.AccountID
		s.fetchOwn(a)
		gtx.Execute(op.InvalidateCmd{})
	}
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
	for _, it := range slices.Concat(s.own, s.capeList(a)) {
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
	if s.base != nil {
		s.body.index = 0
		if s.slim {
			s.body.index = 1
		}
		if s.body.update(gtx, 2) {
			s.slim, s.bodySet = s.body.index == 1, true
			if it.file != "" {
				if it.file == a.settings.Skin && a.settings.SkinSlim == nil {
					drawn := s.base.Slim
					a.settings.SkinSlim = &drawn
				}
				rememberBody(a, it.file, s.slim)
				a.saveSettings()
			}
			s.dress()
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	use, keep := s.use.Clicked(gtx), s.keep.Clicked(gtx)
	slim, chosen := s.slim, s.bodySet || it.slim != nil
	wear := func(it *lookItem) {
		a.settings.UseSkin(it.file)
		a.settings.SkinSlim = &slim
		rememberBody(a, it.file, slim)
		a.saveSettings()
	}
	store := func(use bool) {
		s.save(a, it.name, func() ([]byte, error) { return it.data, nil }, func(mine *lookItem) {
			it.file = mine.file
			if use {
				wear(it)
			} else if chosen {
				rememberBody(a, mine.file, slim)
				a.saveSettings()
			}
			a.say(lang.T("Added %s to your skins.", mine.name))
		})
	}
	apply := func() {
		if it.file != "" {
			wear(it)
		} else {
			store(true)
		}
	}
	switch {
	case s.busy || s.wearing || s.base == nil && use:
	case use && a.settings.AccountID == "":
		apply()
	case use:
		model := *s.base
		model.Slim = slim
		png, folder, wearSkin := it.data, a.dir.Skins(), a.wearSkin
		mine := *it // the item may change while the picture is on its way
		s.send(a, lang.T("The skin could not be worn. %s"), func(ctx context.Context, token string) (err error) {
			if mine.file != "" {
				if png, err = mine.read(folder); err != nil {
					return err
				}
			}
			return wearSkin(ctx, token, png, slim)
		}, func(same bool) {
			if same {
				s.wornSkin, s.wornFile = &model, it.file
			}
			apply()
		})
	case keep:
		store(false)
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
					a.settings.Skin, a.settings.SkinSlim = "", nil
				}
				delete(a.settings.SlimSkins, it.file) // the name may be given again
				a.saveSettings()
				s.reload(a)
			})
	}
}

func (s *skins) updateCape(gtx layout.Context, a *App) {
	if s.back.update(gtx, 2) {
		s.dress()
		gtx.Execute(op.InvalidateCmd{})
	}
	if !s.use.Clicked(gtx) || s.wearing {
		return
	}
	it := s.cape
	keep := func() {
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
	if a.settings.AccountID == "" {
		keep()
		return
	}
	id := ""
	if it != nil {
		own := s.ownCape()
		if own == nil {
			return
		}
		id = own.cape
	}
	wearCape := a.wearCape
	s.send(a, lang.T("The cape could not be worn. %s"), func(ctx context.Context, token string) error {
		return wearCape(ctx, token, id)
	}, func(same bool) {
		if same {
			for _, own := range s.own {
				own.worn = own.cape == id
			}
		}
		keep()
	})
}

// capeList is the looked-up player's capes, and before them the one shown if
// it is not among those or the account's.
func (s *skins) capeList(a *App) []*lookItem {
	list := s.capes
	if a.settings.AccountID != "" && strings.EqualFold(s.who, a.settings.Account) {
		list = nil // the account's own capes are shown already
	}
	if s.cape != nil && !slices.Contains(list, s.cape) && !slices.Contains(s.own, s.cape) && s.ownCape() == nil &&
		!slices.ContainsFunc(list, func(it *lookItem) bool { return it.name == s.cape.name }) {
		return append([]*lookItem{s.cape}, list...)
	}
	return list
}

func (s *skins) layout(gtx layout.Context, a *App) layout.Dimensions {
	s.update(gtx, a)
	t := a.theme
	return layout.Inset{Top: 12, Left: 24, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		ready := gtx
		if s.busy || s.wearing {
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
	state layout.Widget // what to say below the heading, if anything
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
		none := func(gtx layout.Context) layout.Dimensions { return s.capeTile(gtx, a, nil) }
		cells := func(items []*lookItem) (out []layout.Widget) {
			for _, it := range items {
				out = append(out, func(gtx layout.Context) layout.Dimensions { return s.capeTile(gtx, a, it) })
			}
			return out
		}
		name := lang.T("Capes")
		if s.who != "" && len(s.capes) > 0 {
			name = lang.T("Capes of %s", s.who)
		}
		if a.settings.AccountID == "" {
			list = append(list, shelf{name: name, cells: append([]layout.Widget{none}, cells(s.capeList(a))...)})
			break
		}
		mine := shelf{name: lang.T("Your capes"), cells: append([]layout.Widget{none}, cells(s.own)...)}
		switch {
		case s.wardErr != nil:
			text, do := lang.T("Your capes could not be fetched. %s", sentence(s.wardErr)), lang.T("Try again")
			if errors.Is(s.wardErr, auth.ErrExpired) {
				do = lang.T("Sign in")
			}
			mine.state = func(gtx layout.Context) layout.Dimensions {
				return column(gtx, layout.Rigid(t.lines(3, small, medium, mist, text)), gap(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.button(shrinkTo(gtx), &s.again, stone, nil, do)
					}))
			}
		case len(s.own) == 0 && s.wardBusy:
			mine.state = t.text(small, medium, mist, lang.T("Asking Mojang for your capes."))
		case len(s.own) == 0:
			mine.state = t.text(small, medium, mist, lang.T("This account has no capes."))
		}
		list = append(list, mine)
		if others := cells(s.capeList(a)); len(others) > 0 {
			if strings.EqualFold(s.who, a.settings.Account) {
				name = lang.T("Capes")
			}
			list = append(list, shelf{name: name, cells: others})
		}
	}

	space := gtx.Dp(12)
	cols := max(gtx.Constraints.Max.X/(gtx.Dp(132)+space), 1)
	w := gtx.Constraints.Max.X/cols - space
	var rows []layout.Widget
	for _, sh := range list {
		rows = append(rows, pad(4, 0, t.strong(17, white, sh.name)))
		if sh.state != nil {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: 10, Right: 12}.Layout(gtx, sh.state)
			})
		}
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
	used := a.settings.Skin
	if a.settings.AccountID != "" && s.wornSkin != nil {
		used = s.wornFile
	}
	if it.file != "" && it.file == used {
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
			p.draw(gtx, clip.RRect{Rect: image.Rectangle{Max: size}}, 0.5)
		}
	})
}

func (s *skins) capeTile(gtx layout.Context, a *App, it *lookItem) layout.Dimensions {
	click, name, file := &s.noCape, lang.T("No cape"), ""
	if it != nil {
		click, name, file = &it.click, it.name, it.file
	}
	note := ""
	chosen := it == s.cape
	if a.settings.AccountID == "" {
		if file == a.settings.Cape && (it == nil || file != "") {
			note = lang.T("In use")
		}
	} else {
		// Only Mojang knows what is on, and a file of the user's may be a cape of theirs.
		if it == nil && s.wardOf == a.settings.AccountID && !s.wardBusy && s.wardErr == nil && s.wornCape() == nil || it != nil && it.worn {
			note = lang.T("In use")
		}
		chosen = chosen || it != nil && it.pix != nil && it == s.ownCape()
	}
	return a.lookTile(gtx, click, chosen, name, a.theme.text(small, medium, gold, note), 1.2, func(gtx layout.Context, size image.Point) {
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
	signedIn := a.settings.AccountID != ""

	name, about, button, can := lang.T("No cape"), "", lang.T("Use this cape"), true
	var rows []layout.FlexChild
	link := func(c *clickable, name string, ic *icon) {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.actionRow(gtx, c, action{name: name, icon: ic})
		}))
	}
	var body layout.Widget
	if s.tab.index == tabCapes {
		about = lang.T("Your account can only wear capes it has been given.")
		file := ""
		if s.cape != nil {
			name, about, file = s.cape.name, s.cape.note, s.cape.file
		} else {
			button = lang.T("Wear no cape")
		}
		used, own := false, s.ownCape()
		switch {
		case !signedIn:
			used = file == a.settings.Cape && (s.cape == nil || file != "")
		case s.wardBusy && len(s.own) == 0 || s.wardErr != nil:
			can = false // it is not known what the account owns
		case s.cape == nil:
			used = s.wornCape() == nil
		case own != nil:
			used = own.worn
		case s.worn != nil:
			button, can = lang.T("You do not own this cape"), false
		default:
			can = false // still being read
		}
		if used {
			button, can = lang.T("In use"), false
		}
		if s.worn != nil && s.worn.HasElytra() {
			body = func(gtx layout.Context) layout.Dimensions {
				return s.back.layout(gtx, t, lang.T("Cape"), lang.T("Elytra"))
			}
		}
	} else {
		it := s.selected
		name, about, button = it.name, "", lang.T("Use this skin")
		if s.skinInUse(a) {
			button, can = lang.T("In use"), false
		}
		if it.file == "" {
			link(&s.keep, lang.T("Save to my skins"), &iconPlus)
		} else {
			link(&s.folder, lang.T("Open folder"), &iconFolder)
			link(&s.trash, lang.T("Move to trash"), &iconTrash)
		}
		if s.err != nil {
			about, button, can = s.err.Error(), lang.T("Not usable"), false
		} else if s.base != nil {
			body = func(gtx layout.Context) layout.Dimensions {
				return column(gtx,
					layout.Rigid(t.text(small, medium, mist, lang.T("Body"))), gap(2),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.body.layout(gtx, t, lang.T("Normal"), lang.T("Slim"))
					}))
			}
		}
	}
	note := lang.T("Sign in to wear it in the game.")
	if signedIn {
		note = lang.T("Everybody sees it in the game.")
	}
	head := []layout.FlexChild{layout.Rigid(t.strong(18, white, name))}
	if about != "" {
		head = append(head, layout.Rigid(t.lines(3, small, medium, mist, about)))
	}
	if body != nil {
		head = append(head, gap(8), layout.Rigid(body))
	}
	head = append(head, gap(12),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !can || s.wearing || s.busy {
				gtx = gtx.Disabled()
			}
			return t.button(gtx, &s.use, gold, nil, button)
		}),
		gap(8),
		layout.Rigid(t.lines(2, small, medium, mist, note)),
		gap(8))

	// The player gets what the controls below leave.
	m := op.Record(gtx.Ops)
	under := gtx
	under.Constraints.Min = image.Point{}
	d := pad(14, 14, func(gtx layout.Context) layout.Dimensions {
		return column(gtx, append(head, rows...)...)
	})(under)
	call := m.Stop()
	s.player3D(gtx, image.Pt(size.X, max(size.Y-d.Size.Y, 0)))
	defer op.Offset(image.Pt(0, size.Y-d.Size.Y)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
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
