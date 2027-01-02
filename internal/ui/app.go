// Package ui draws the launcher's window. All state in this package belongs
// to the window goroutine; other goroutines hand results over through async.
package ui

import (
	"cmp"
	"context"
	"image"
	"image/color"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/x/explorer"
	"golang.org/x/image/draw"

	"github.com/froyln/tequila-launcher/internal/auth"
	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/crafty"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/launch"
	"github.com/froyln/tequila-launcher/internal/migrate"
	"github.com/froyln/tequila-launcher/internal/mods"
	"github.com/froyln/tequila-launcher/internal/mojang"
	"github.com/froyln/tequila-launcher/internal/scene"
	"github.com/froyln/tequila-launcher/internal/soft"
	"github.com/froyln/tequila-launcher/internal/themes"
	"github.com/froyln/tequila-launcher/internal/update"
)

type page int

const (
	pageLibrary page = iota
	pageDiscover
	pageSkins
	pageShots
	pageSettings
	pageCount // the pages above have a tab
	pageForm
	pageContents
	pageImport
	pageTrash
	pageExport
	pageSaves
)

// App is the state of the whole window.
type App struct {
	dir      core.Dir
	settings core.Settings
	theme    *theme
	page     page
	tabs     [pageCount]clickable
	title    titleBar

	worlds   pictures // painted here
	web      pictures // downloaded
	local    pictures // the user's own files
	viewSize image.Point
	size     image.Point // of the window, in the last frame
	backdrop backdrop

	library  library
	skins    skins
	shots    shots
	discover discover
	prefs    prefs
	contents contents
	form     *instanceForm

	// modal, when set, is drawn above everything and takes all input.
	modal     layout.Widget
	awaited   *awaited // the dialog that waits for downloads, if it is that one
	pop       glide    // makes a new dialog grow into place
	no, yes   clickable
	modalArea struct{ outside, inside int }
	modalAt   *image.Point // set for a menu, which opens at the mouse

	look        *themes.Theme // the theme in use, or nil for the launcher's own look
	lookTurn    int           // counts how often one was put on, to read its picture again
	wall        *picture      // the background of the theme that was drawn last
	wallOf      string        // and whose it is
	gallery     gallery       // the themes page in Settings
	themeOffers func(context.Context) ([]themes.Offer, error)
	getTheme    func(context.Context, core.Dir, themes.Offer) (themes.Theme, error)

	runs           map[string]*run // by instance
	player         player
	jobs           map[string]*job // installations under way
	getPack        func(context.Context, core.Dir, content.Source, content.Project, content.Version, int, *mods.Job) (core.Instance, []mods.Missing, error)
	movePack       func(context.Context, core.Dir, content.Source, string, content.Version, *mods.Job) (mods.Report, error)
	getPackFile    func(context.Context, core.Dir, []content.Source, mods.PackFile, int, *mods.Job) (core.Instance, []mods.Missing, error)
	makeExport     func(context.Context, core.Dir, mods.Describer, mods.Export, *os.File, *mods.Job) ([]string, error)
	repairGame     func(context.Context, core.Dir, core.Instance, *launch.Progress) error
	getMods        func(context.Context, core.Dir, content.Source, core.Instance, []mods.Want, *mods.Job) ([]mods.Item, error)
	sites          []content.Source // instead of the real ones, for tests
	loaderVersions func(context.Context, core.Loader, string) ([]string, string, error)
	loaderGames    func(context.Context, core.Loader) (func(game string) bool, error)
	games          map[core.Loader]func(game string) bool // what loaderGames gave, see gamesFor
	startGame      func(context.Context, core.Dir, core.Instance, launch.Player, *launch.Progress) (process, string, error)
	// The account services, and what is asked about players.
	renew         func(ctx context.Context, uuid string) (auth.Session, error, error)
	forget        func(uuid string) error
	fetchWardrobe func(ctx context.Context, token string) (mojang.Wardrobe, error)
	wearSkin      func(ctx context.Context, token string, png []byte, slim bool) error
	wearCape      func(ctx context.Context, token, id string) error
	fetchWorn     func(ctx context.Context, player string) (mojang.Worn, error)
	fetchPast     func(ctx context.Context, player string) (crafty.History, error)

	news        news
	toast       toast
	enter       glide           // slides a page in
	slide       glide           // how far the panel is open, in percent
	slideOn     page            // the page whose panel that is
	panel       image.Rectangle // where the panel was drawn last
	panelPixels int             // how wide it is
	wide        bool            // whether the window has room to spare
	marks       [3]glide        // position and size of the mark on the current tab
	values      map[string]any
	heads       map[string]*head                             // by the UUID of the account
	pick        func(kinds ...string) (io.ReadCloser, error) // asks the user for a file
	pickDir     func() (string, error)
	saveAs      func(name string) (io.WriteCloser, error)
	places      func() []string // where other launchers may be
	imports     *imports
	trash       trash
	exports     *exports
	saves       saves
	picking     bool
	away        bool // another window has the focus
	turns       int  // see turn
	leaving     bool // the user wants to close whatever is going on
	quit        func()
	movie       *movie

	invalidate func()
	drawing    sync.Mutex // held for every frame, as rest runs on another goroutine
	mu         sync.Mutex
	queue      []func()
	work       sync.WaitGroup // what async has started
}

func newApp(dir core.Dir, invalidate func()) (*App, error) {
	th, err := newTheme()
	if err != nil {
		return nil, err
	}
	a := &App{dir: dir, theme: th, invalidate: invalidate, viewSize: image.Pt(1600, 900), loaderVersions: launch.LoaderVersions, loaderGames: launch.Games, games: map[core.Loader]func(string) bool{}, startGame: startGame, renew: renew, forget: auth.Forget, fetchWardrobe: mojang.FetchWardrobe, wearSkin: mojang.WearSkin, wearCape: mojang.WearCape, fetchWorn: mojang.FetchWorn, fetchPast: crafty.Fetch, repairGame: launch.Repair, getMods: mods.Install, getPack: mods.InstallPack, movePack: mods.UpdatePack, getPackFile: mods.InstallPackFile, makeExport: mods.ExportPack, places: migrate.Places, themeOffers: themes.Offers, getTheme: themes.Install}
	th.async = a.async
	a.worlds = pictures{app: a, workers: 1, budget: 20 << 20}
	a.web = pictures{app: a, workers: 6, budget: 16 << 20}
	a.local = pictures{app: a, workers: 2, budget: 20 << 20}
	a.values, a.heads = map[string]any{}, map[string]*head{}
	s, err := dir.LoadSettings()
	a.settings = s
	lang.Use(cmp.Or(s.Language, systemLanguage))
	a.library.selected = s.Selected
	if err != nil {
		a.fail(lang.T("Your settings could not be read, so the defaults are in use. %s", err.Error()))
	}
	a.loadLook()
	a.async(func() func() {
		err := mods.Recover(dir) // before anything is read or started
		launch.CleanUp(dir)
		games := a.findGames()
		return func() {
			games()
			if err != nil {
				a.fail(sentence(err))
			}
			a.library.reload(a)
		}
	})
	a.async(func() func() {
		dir.Leftovers() // may be large, so nothing waits for it
		return nil
	})
	return a, nil
}

// systemLanguage is the language of the system. Tests leave it alone.
var systemLanguage = "en"

// Run opens the window and returns when it is closed.
func Run(dir core.Dir) error {
	systemLanguage = lang.System()
	if !dir.Lock() {
		s, _ := dir.LoadSettings()
		lang.Use(cmp.Or(s.Language, systemLanguage))
		return sayOpen()
	}
	w := new(app.Window)
	w.Option(app.Title("Tequila"), app.Size(1180, 740), app.MinSize(960, 620))
	light, bare := soft.Available() // no graphics driver, which takes half of the memory
	var view soft.Window
	w.Option(app.CustomRenderer(light))
	a, err := newApp(dir, w.Invalidate)
	if err != nil {
		return err
	}
	files := explorer.NewExplorer(w)
	a.pick = files.ChooseFile
	a.pickDir = files.ChooseFolder
	a.saveAs = files.CreateFile
	a.quit = func() { w.Perform(system.ActionClose) }
	a.title.wanted, a.title.do = light && bare, w.Perform
	a.news.latest, a.news.install, a.news.possible = update.Newest, update.Install, update.Possible()
	a.lookForNews()
	go update.CleanUp()
	var undo func()
	if !light {
		undo = oneDriver()
	}
	var ops op.Ops
	focused := true
	idle := time.AfterFunc(restAfter, func() {
		view.Rest()
		a.rest()
	})
	for {
		ev := w.Event()
		files.ListenEvents(ev)
		switch e := ev.(type) {
		case *app.ClosingEvent:
			if !a.mayClose() {
				e.Abort()
				w.Invalidate()
			} else {
				view.Close()
			}
		case app.DestroyEvent:
			if a.settings.Selected != a.library.selected {
				a.settings.Selected = a.library.selected
				a.saveSettings()
			}
			update.Finish()
			if a.news.restart && e.Err == nil {
				dir.Unlock()
				return update.Restart()
			}
			return e.Err
		case app.ConfigEvent:
			// The user may have changed files while in another program.
			if e.Config.Focused && !focused {
				a.refresh()
			}
			focused = e.Config.Focused
			a.drawing.Lock()
			a.away = !focused
			a.title.mode = e.Config.Mode
			a.drawing.Unlock()
			idle.Reset(restAfter)
		case app.ViewEvent:
			if light {
				if err := view.Attach(e); err != nil {
					return err
				}
			}
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			a.drawing.Lock()
			a.window(gtx)
			a.drawing.Unlock()
			e.Frame(gtx.Ops)
			if light {
				if err := view.Frame(gtx.Ops, e.Size, e.Metric.PxPerDp); err != nil {
					return err
				}
			}
			if undo != nil { // the first frame has loaded the driver
				undo()
				undo = nil
			}
			idle.Reset(restAfter)
		}
	}
}

// sayOpen is all that a second copy of the launcher shows.
func sayOpen() error {
	t, err := newTheme()
	if err != nil {
		return err
	}
	w := new(app.Window)
	w.Option(app.Title("Tequila"), app.Size(460, 220), app.MinSize(420, 200))
	light, bare := soft.Available()
	light = light && !bare // as Gio only draws a title bar with the graphics card
	var view soft.Window
	w.Option(app.CustomRenderer(light))
	var ops op.Ops
	var done clickable
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case *app.ClosingEvent:
			view.Close()
		case app.ViewEvent:
			if light {
				if err := view.Attach(e); err != nil {
					return err
				}
			}
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			if done.Clicked(gtx) {
				w.Perform(system.ActionClose)
			}
			paint.Fill(gtx.Ops, hollow)
			t.message(gtx, lang.T("Tequila is already open"), lang.T("Go on in its window. Two at once could damage your instances."), func(gtx layout.Context) layout.Dimensions {
				return t.button(gtx, &done, gold, nil, lang.T("Close"))
			})
			e.Frame(gtx.Ops)
			if light {
				if err := view.Frame(gtx.Ops, e.Size, e.Metric.PxPerDp); err != nil {
					return err
				}
			}
		}
	}
}

// mayClose reports whether the window can close, or asks if something is still
// being downloaded, installed or copied. Games go on by themselves.
func (a *App) mayClose() bool {
	if a.unsaved() {
		a.leave(func() {
			a.goTo(pageLibrary)
			a.quit() // which may ask about downloads
		})
		return false
	}
	if a.leaving || !a.working() {
		return true
	}
	a.ask(lang.T("Close Tequila now?"), lang.T("Something is still being downloaded, installed or copied. It stops if you close, and you can start it again later."), lang.T("Keep going"), lang.T("Close"), func() {
		a.leaving = true
		for _, r := range a.runs {
			if !r.over && r.game == nil {
				r.cancel()
			}
		}
		for _, j := range a.jobs {
			j.cancel()
		}
		a.quit()
	})
	return false
}

// working reports whether something is under way that ends with the launcher.
func (a *App) working() bool {
	for _, r := range a.runs {
		if !r.over && r.game == nil { // still getting ready
			return true
		}
	}
	n := len(a.jobs)
	if j := a.jobs[updateKey]; j != nil && j.silent { // it is done at the next start
		n--
	}
	return n > 0
}

// refresh reads again what the user may have changed outside the launcher.
func (a *App) refresh() {
	a.library.reload(a)
	a.gallery.open = false // the files of themes are read again
	switch a.page {
	case pageSkins:
		a.skins.reload(a)
	case pageShots:
		a.shots.reload(a)
	case pageContents:
		a.contents.reload(a)
	case pageSaves:
		a.saves.reload(a)
	case pageTrash:
		a.trash.reload(a)
	}
}

// async runs work on its own goroutine. The function it returns, if any, runs
// on the window goroutine before the next frame and may change the state.
func (a *App) async(work func() func()) {
	a.work.Go(func() {
		done := work()
		if done == nil {
			return
		}
		a.mu.Lock()
		a.queue = append(a.queue, done)
		a.mu.Unlock()
		a.invalidate()
	})
}

// turn starts a new reading for a page. What it returns tells whether that is
// still the last one: an older one can take longer, and would bring back what
// has changed since.
func (a *App) turn(of *int) (last func() bool) {
	a.turns++
	n := a.turns
	*of = n
	return func() bool { return *of == n }
}

// say shows a message that goes away by itself. fail shows one that stays
// until it is dismissed.
func (a *App) say(msg string)  { a.toast = toast{text: msg} }
func (a *App) fail(msg string) { a.toast = toast{text: msg, bad: true} }

func (a *App) saveSettings() {
	if err := a.dir.SaveSettings(a.settings); err != nil {
		a.fail(lang.T("Your settings could not be saved. %s", err.Error()))
	}
}

// open shows a folder or web page with the system's own program.
func (a *App) open(target string) {
	name, args := "xdg-open", []string{target}
	switch runtime.GOOS {
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", target}
	case "darwin":
		name = "open"
	}
	a.async(func() func() {
		if err := exec.Command(name, args...).Run(); err != nil {
			return func() { a.fail(lang.T("Could not open %s. %s", target, err.Error())) }
		}
		return nil
	})
}

const navWidth = unit.Dp(190)

// panelWidth is the column beside a page that shows what is selected.
func (a *App) panelWidth() unit.Dp {
	switch a.settings.PanelWidth {
	case "narrow":
		return 220
	case "wide":
		return 320
	}
	return 260
}

// featured is the instance the panel shows. Settings has a preview of it.
func (a *App) featured() *instanceItem {
	it := a.library.current()
	if it == nil && a.page == pageSettings && len(a.library.items) > 0 {
		it = a.library.items[0]
	}
	return it
}

// panelWanted reports whether the page has something to show in a panel.
func (a *App) panelWanted(now time.Time) bool {
	switch a.page {
	case pageLibrary:
		return a.settings.Panel != "hidden" && a.library.current() != nil && !now.Before(a.library.openAt)
	case pageSkins:
		return a.skins.shows()
	case pageSettings:
		return a.prefs.section.index == sectionPanel && a.settings.Panel != "hidden" && a.featured() != nil
	}
	return false
}

// movePanel slides the panel in when there is something to show, and out
// again when there is not. A panel left behind on another page just goes.
func (a *App) movePanel(gtx layout.Context) {
	want := a.panelWanted(gtx.Now)
	if a.slideOn != a.page || !a.slide.begun {
		a.slide.from(0)
		a.slideOn = a.page
	}
	target := float32(0)
	if want {
		target = 100
	}
	a.slide.to(gtx, target, 15)
}

// arrange divides the window between navigation and the rest.
func (a *App) arrange(gtx layout.Context) (nav, rest image.Rectangle) {
	rest = image.Rectangle{Max: gtx.Constraints.Max}
	// Beyond this width things would only be further apart.
	if spare := rest.Dx() - gtx.Dp(1920); spare > 0 {
		rest.Min.X, rest.Max.X = spare/2, rest.Max.X-spare/2
	}
	switch n := gtx.Dp(navWidth); a.settings.Tabs {
	case "left":
		nav, rest.Min.X = image.Rect(rest.Min.X, 0, rest.Min.X+n, rest.Max.Y), rest.Min.X+n
	case "right":
		nav, rest.Max.X = image.Rect(rest.Max.X-n, 0, rest.Max.X, rest.Max.Y), rest.Max.X-n
	}
	return nav, rest
}

// besides takes the room for the panel from a page. The panel is a card, at
// most as tall as the page. The page gives way before it slides in and waits
// until it has left, so they never overlap.
func (a *App) besides(gtx layout.Context, page image.Rectangle) (left, panel image.Rectangle) {
	if a.slide.at <= 0 {
		return page, panel
	}
	w, edge, top := gtx.Dp(a.panelWidth()), gtx.Dp(24), gtx.Dp(12)
	panel = image.Rect(page.Max.X-edge-w, page.Min.Y+top, page.Max.X-edge, page.Max.Y-edge)
	if a.settings.Panel == "left" {
		panel = panel.Add(image.Pt(page.Min.X+edge-panel.Min.X, 0))
		page.Min.X = panel.Max.X
	} else {
		page.Max.X = panel.Min.X - gtx.Dp(8)
	}
	return page, panel
}

// within draws w in a part of the window.
func within(gtx layout.Context, r image.Rectangle, w layout.Widget) {
	defer op.Offset(r.Min).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(r.Size())
	w(gtx)
}

func (a *App) layout(gtx layout.Context) layout.Dimensions {
	a.mu.Lock()
	queue := a.queue
	a.queue = nil
	a.mu.Unlock()
	for _, f := range queue {
		f()
	}
	a.worlds.nextFrame()
	a.web.nextFrame()
	a.local.nextFrame()
	a.values["calm"] = a.settings.Calm
	gtx.Values = a.values
	size := gtx.Constraints.Max
	if a.size != size {
		if a.size != (image.Point{}) {
			a.values["resized"] = gtx.Now
		}
		a.size = size
	}
	// A larger interface, as far as the window has room for it.
	scale := float32(a.settings.Scale) / 100
	scale = min(scale, max(float32(size.X)/float32(gtx.Dp(940)), 1), max(float32(size.Y)/float32(gtx.Dp(610)), 1))
	gtx.Metric.PxPerDp *= scale
	gtx.Metric.PxPerSp *= scale
	a.wide = size.X >= gtx.Dp(1180)
	a.panelPixels = gtx.Dp(a.panelWidth())
	a.dress(a.look)
	a.theme.setFont(fontName)
	if a.page != pageSettings || a.prefs.section.index != sectionThemes {
		a.gallery.open = false
	}
	base := gtx
	a.theme.covered = a.modal != nil
	if a.modal != nil {
		base = gtx.Disabled()
	}
	// The whole window reports clicks, for menus to open there.
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &a.backdrop.tag)
	a.movePanel(gtx)
	nav, page := a.arrange(gtx)
	rest, panel := page, image.Rectangle{}
	a.layoutBackdrop(gtx)
	if a.page == pageShots && a.shots.open != "" {
		a.shots.layoutViewer(base, a)
	} else {
		if nav.Empty() {
			within(base, page, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = 0
				d := a.topBar(gtx, size.X)
				page.Min.Y += d.Size.Y
				return d
			})
		} else {
			within(base, nav, a.sideBar)
		}
		page, panel = a.besides(gtx, page)
		if a.toast.text != "" && a.page != pageForm {
			page.Max.Y -= a.toast.tall // so that it covers nothing
		}
		slide := op.Offset(image.Pt(0, int(a.enter.to(gtx, 0, 16)))).Push(gtx.Ops)
		within(base, page, a.layoutPage)
		slide.Pop()
		if !panel.Empty() {
			// While it slides, the panel is drawn partly beyond the edge.
			seen, off := panel, int(float32(panel.Dx()+gtx.Dp(24))*(1-a.slide.at/100))
			if a.settings.Panel == "left" {
				off = -off
			}
			edge := clip.Rect(rest).Push(gtx.Ops)
			within(base, seen.Add(image.Pt(off, 0)), a.layoutCard)
			edge.Pop()
		}
		if a.page == pageLibrary {
			a.library.catchSecond(base, a)
		}
	}
	a.panel = panel
	a.layoutToast(gtx, rest, panel)
	if a.modal != nil {
		a.theme.covered = false
		a.layoutModal(gtx)
	}
	area.Pop()
	if a.movie != nil && !a.movie.shown {
		a.movie = nil // out of sight, so it need not use memory
	} else if a.movie != nil {
		a.movie.shown = false
	}
	return layout.Dimensions{Size: size}
}

func (a *App) layoutPage(gtx layout.Context) layout.Dimensions {
	switch a.page {
	case pageSkins:
		return a.skins.layout(gtx, a)
	case pageShots:
		return a.shots.layout(gtx, a)
	case pageDiscover:
		return a.discover.layout(gtx, a)
	case pageSettings:
		return a.prefs.layout(gtx, a)
	case pageForm:
		return a.form.layout(gtx)
	case pageContents:
		return a.contents.layout(gtx, a)
	case pageImport:
		return a.imports.layout(gtx, a)
	case pageTrash:
		return a.trash.layout(gtx, a)
	case pageExport:
		return a.exports.layout(gtx, a)
	case pageSaves:
		return a.saves.layout(gtx, a)
	}
	return a.library.layout(gtx, a)
}

func (a *App) layoutPanel(gtx layout.Context) layout.Dimensions {
	if a.page == pageSkins {
		return a.skins.layoutPanel(gtx, a)
	}
	return a.library.layoutPanel(gtx, a)
}

// backdrop is the picture behind everything. Changing it blends the old one
// into the new one.
type backdrop struct {
	now, old  scenery
	changed   time.Time
	last      sight
	hazed     hazed
	hazeImage paint.ImageOp
	tag       struct{ _ byte } // event tag for the pointer
	mouse     f32.Point        // where it was pressed last
}

// sight says what to show, and scenery is the picture of it.
type sight struct {
	world world
	keep  bool   // store the painted world on disk
	own   string // the user's own picture, instead of the world
	shot  string // a screenshot, instead of the world
}

type scenery struct {
	*picture
	focus float32 // which part of the width matters most
	gif   string  // the file, if it moves
}

const blend = 280 * time.Millisecond

func (a *App) sight() sight {
	if a.page == pageForm {
		return sight{world: a.form.world(), own: a.form.picture}
	}
	it := a.featured()
	if it == nil { // with nothing selected the last one stays
		if a.backdrop.last == (sight{}) {
			return sight{world: world{scene: "agave", seed: 1}, keep: true}
		}
		return a.backdrop.last
	}
	s := sight{world: it.world, keep: true, own: it.Picture}
	if s.own == "" {
		switch a.settings.PanelPicture {
		case "own":
			s.own = a.settings.Picture
		case "shot":
			s.shot = it.shot
		}
	}
	a.backdrop.last = s
	return s
}

// see returns the picture of a sight. A file that cannot be read any more
// falls back to the world.
func (a *App) see(s sight) scenery {
	side := panelSide
	if a.page == pageForm && !a.minimal() {
		side = fullSide
	}
	if s.own != "" {
		if p, bad := a.own(s.own, side); !bad {
			v := scenery{picture: p, focus: 0.5}
			if strings.HasSuffix(s.own, ".gif") {
				v.gif = s.own
			}
			return v
		}
	}
	if s.shot != "" {
		if p := a.shot(s.shot, side); p != nil || !a.local.bad(shotName(s.shot, side)) {
			return scenery{picture: p, focus: 0.5}
		}
	}
	if a.minimal() || a.page != pageForm { // only the form shows a world in full
		return scenery{picture: a.small(s.world, s.keep, a.panelPixels), focus: scene.Landmark(uint64(s.world.seed))}
	}
	return scenery{picture: a.view(s.world, s.keep), focus: scene.Landmark(uint64(s.world.seed))}
}

// blending returns how far the picture has taken the place of the one before.
func (b *backdrop) blending(gtx layout.Context) float32 {
	if calm(gtx) {
		return 1
	}
	return min(float32(gtx.Now.Sub(b.changed))/float32(blend), 1)
}

// haze is a hint of the picture behind the pages: far out of focus, and nearly as
// dark as what lies around it. All of that, and the change from one picture to the
// next, is worked out on a handful of pixels. On the graphics card it took three
// layers as large as the window, and another one that stayed in its memory.
func (b *backdrop) haze(gtx layout.Context, size image.Point) {
	// A change of something this dark and blurred is as smooth in a few steps,
	// and each of them draws the whole window again.
	t := float32(int(b.blending(gtx)*6)) / 6
	h := hazed{b.old.picture, b.now.picture, t, obsidian, hollow}
	if h.t < 1 {
		again(gtx)
	} else {
		b.old, h.old = scenery{}, nil
	}
	if h != b.hazed {
		b.hazed, b.hazeImage = h, paint.NewImageOp(h.paint())
	}
	cover(gtx, b.hazeImage, size)
}

// hazed is what a haze is made of.
type hazed struct {
	old, now       *picture
	t              float32
	behind, shadow color.NRGBA
}

var smoother = draw.CatmullRom.NewScaler(160, 88, 40, 22)

// darken darkens each value of red, green and blue as the shadow at 94 % over
// it does. Light is what is mixed, as Gio does, and not the numbers that stand
// for it. The last ones are kept, as they only change with the theme.
var darken = func() func(color.NRGBA) *[3][256]uint8 {
	var of color.NRGBA
	var shade *[3][256]uint8
	return func(shadow color.NRGBA) *[3][256]uint8 {
		if shade != nil && shadow == of {
			return shade
		}
		of, shade = shadow, new([3][256]uint8)
		light := func(v uint8) float64 { return math.Pow(float64(v)/255, 2.2) }
		for i, s := range [3]uint8{shadow.R, shadow.G, shadow.B} {
			for v := range shade[i] {
				shade[i][v] = uint8(math.Pow(light(uint8(v))*0.063+light(s)*0.937, 1/2.2)*255 + 0.5)
			}
		}
		return shade
	}
}()

func (h hazed) paint() *image.RGBA {
	shade := darken(h.shadow)
	small := image.NewRGBA(image.Rect(0, 0, 40, 22))
	draw.Draw(small, small.Rect, image.NewUniform(h.behind), image.Point{}, draw.Src)
	if h.old != nil && h.old.soft != nil {
		draw.Draw(small, small.Rect, h.old.soft, image.Point{}, draw.Over)
	}
	if h.now != nil && h.now.soft != nil {
		part := image.NewUniform(color.Alpha{A: uint8(h.t * 255)})
		draw.DrawMask(small, small.Rect, h.now.soft, image.Point{}, part, image.Point{}, draw.Over)
	}
	smooth := image.NewRGBA(image.Rect(0, 0, 160, 88))
	smoother.Scale(smooth, smooth.Rect, small, small.Rect, draw.Src, nil)
	for i := range smooth.Pix {
		if i%4 < 3 {
			smooth.Pix[i] = shade[i%4][smooth.Pix[i]]
		}
	}
	return smooth
}

// blended draws the picture, and the one before it while they change places.
func (a *App) blended(gtx layout.Context, draw func(scenery)) {
	b := &a.backdrop
	if t := b.blending(gtx); t < 1 {
		draw(b.old)
		o := paint.PushOpacity(gtx.Ops, t)
		draw(b.now)
		o.Pop()
		again(gtx)
		return
	}
	b.old = scenery{}
	draw(b.now)
}

// sharp draws the picture in focus, cut into shape.
func (a *App) sharp(gtx layout.Context, shape clip.RRect, middle bool) {
	size := shape.Rect.Size()
	a.blended(gtx, func(v scenery) {
		if v.picture == nil {
			return
		}
		focus := v.focus
		if middle {
			if focus < 0.5 { // the form covers the left, so the building goes right
				w := float32(size.X)
				flip := f32.AffineId().Scale(f32.Pt(w/2, 0), f32.Pt(-1, 1))
				defer op.Affine(flip).Push(gtx.Ops).Pop()
			}
			focus = 0.5
		}
		if v.gif != "" && v.picture == a.backdrop.now.picture {
			if f, ok := a.play(gtx, v.gif); ok {
				defer outline(shape).Push(gtx.Ops).Pop()
				coverAt(gtx, f, size, focus)
				return
			}
		}
		v.picture.draw(gtx, shape, focus)
	})
}

// layoutBackdrop draws what lies behind everything: the world of the form, and
// elsewhere just a hint of the picture.
func (a *App) layoutBackdrop(gtx layout.Context) {
	size := gtx.Constraints.Max
	b := &a.backdrop
	for {
		// Releases matter although nothing is done with them: Gio can lose one that
		// nobody asked for, and would then ignore the next click. Movement is left
		// out, as every step would draw the window again.
		ev, ok := gtx.Event(pointer.Filter{Target: &b.tag, Kinds: pointer.Press | pointer.Release})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			b.mouse = e.Position
		}
	}
	if a.library.loaded {
		if v := a.see(a.sight()); v.picture != nil && v.picture != b.now.picture {
			b.old, b.now, b.changed = b.now, v, gtx.Now
		}
	}
	all := image.Rectangle{Max: size}
	if a.wallpaper(gtx, size) {
		return
	}
	switch {
	case a.page == pageForm && !a.minimal():
		fill(gtx, obsidian, all)
		a.sharp(gtx, clip.RRect{Rect: all}, true)
	case a.minimal() || a.settings.Plain:
		fill(gtx, ground, all)
		return
	default:
		b.haze(gtx, size)
	}
	if a.settings.Tabs == "top" {
		fade(gtx, alpha(hollow, 0xf8), image.Rect(0, 0, size.X, gtx.Dp(130)), image.Point{}, image.Pt(0, gtx.Dp(130)))
	}
}

// layoutCard draws the panel as a card that ends where its content does.
func (a *App) layoutCard(gtx layout.Context) layout.Dimensions {
	gtx.Constraints.Min.Y = 0
	m := op.Record(gtx.Ops)
	d := a.layoutPanel(gtx)
	call := m.Stop()
	r := image.Rectangle{Max: d.Size}
	// Everything in it keeps inside by itself. To cut it would take a pass over
	// the card for every line of text.
	paint.FillShape(gtx.Ops, alpha(obsidian, opacity(0xff)), outline(clip.UniformRRect(r, gtx.Dp(unit.Dp(cardEdge)))))
	call.Add(gtx.Ops)
	return d
}

func (a *App) goTo(p page) {
	if p != a.page {
		a.enter.from(18)
	}
	a.page, a.form = p, nil
	switch p {
	case pageSkins:
		a.skins.visit(a)
	case pageShots:
		a.shots.reload(a)
	case pageSaves:
		a.saves.reload(a)
	case pageTrash:
		a.prefs.measured = false
		a.trash.reload(a)
	}
}

var tabs = [pageCount]struct {
	name string
	icon *icon
}{
	{"Instances", &iconCube}, {"Discover", &iconSearch}, {"Skins", &iconPlayer},
	{"Screenshots", &iconPicture}, {"Settings", &iconGear},
}

// tab handles one entry of the navigation and returns its colour.
func (a *App) tab(gtx layout.Context, i int) (c *clickable, fg color.NRGBA, active bool) {
	c = &a.tabs[i]
	if c.Clicked(gtx) {
		a.leave(func() { a.goTo(page(i)) })
		gtx.Execute(op.InvalidateCmd{})
	}
	at := a.page
	switch {
	case at == pageTrash:
		at = pageSettings
	case at > pageCount:
		at = pageLibrary
	}
	active = at == page(i)
	fg = mist
	if active || c.Hovered() || a.page == pageForm && !a.minimal() { // there they lie on a world
		fg = white
	}
	return c, fg, active
}

// account says who plays, and leads to the other accounts or to signing in. It is
// left out while nobody can sign in.
func (a *App) account(gtx layout.Context, side unit.Dp) layout.Dimensions {
	name, does := a.settings.Account, lang.T("Account of %s", a.settings.Account)
	if a.settings.AccountID == "" {
		if auth.ClientID == "" {
			return layout.Dimensions{}
		}
		name, does = lang.T("Sign in"), lang.T("Sign in with Microsoft")
	}
	c := &a.player.nav
	if c.Clicked(gtx) {
		if a.settings.AccountID == "" {
			a.signIn(func() {})
		} else {
			a.pickAccount()
		}
		gtx.Execute(op.InvalidateCmd{})
	}
	fg := mist
	if c.Hovered() || a.page == pageForm && !a.minimal() {
		fg = white
	}
	return c.layout(gtx, does, pad(10, side, func(gtx layout.Context) layout.Dimensions {
		return row(gtx, layout.Rigid(a.head(a.settings.AccountID, a.settings.Account, 18, fg)), gap(8), layout.Rigid(a.theme.strong(label, fg, name)))
	}))
}

// pickAccount opens the menu of the accounts.
func (a *App) pickAccount() {
	list := a.settings.Accounts
	var names []string
	chosen := 0
	for i, who := range list {
		names = append(names, who.Name)
		if who.ID == a.settings.AccountID {
			chosen = i
		}
	}
	names = append(names, lang.T("Add another account"), lang.T("Manage accounts"))
	a.pickFrom(names, chosen, func(i int) {
		switch {
		case i < len(list):
			a.useAccount(list[i].ID)
		case i == len(list):
			a.signIn(func() {})
		default:
			a.leave(func() {
				a.goTo(pageSettings)
				a.prefs.section.index = sectionAccount
				a.prefs.list.Position = layout.Position{}
			})
		}
	})
}

// topBar draws the tabs above the page. With the panel on the left they keep
// to the right, so that they stay put when it comes and goes.
func (a *App) topBar(gtx layout.Context, window int) layout.Dimensions {
	t := a.theme
	return layout.Inset{Top: 14, Left: 24, Right: 12, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			x := 0 // where the next child goes
			put := func(w layout.Widget) layout.FlexChild {
				return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := w(gtx)
					x += d.Size.X
					return d
				})
			}
			space := func(d unit.Dp) layout.FlexChild { return put(layout.Spacer{Width: d}.Layout) }
			var mark image.Rectangle
			children := []layout.FlexChild{
				put(agave(28, gold)), space(8),
			}
			if window >= gtx.Dp(1100) { // a small window needs the room for the tabs
				children = append(children, put(wordmark(white)), space(24))
			}
			for i := range a.tabs {
				children = append(children, put(func(gtx layout.Context) layout.Dimensions {
					c, fg, active := a.tab(gtx, i)
					d := c.layout(gtx, lang.T(tabs[i].name), pad(10, 12, t.strong(17, fg, lang.T(tabs[i].name))))
					if active {
						in := gtx.Dp(12)
						mark = image.Rect(x+in, d.Size.Y-gtx.Dp(3), x+d.Size.X-in, d.Size.Y)
					}
					return d
				}))
			}
			d := row(gtx, children...)
			left, right := a.marks[0].to(gtx, float32(mark.Min.X), 20), a.marks[1].to(gtx, float32(mark.Max.X), 20)
			sheet(gtx, gold, image.Rect(int(left), mark.Min.Y, int(right), mark.Max.Y))
			if room := gtx.Constraints.Max.X - d.Size.X; room > gtx.Dp(110) {
				gtx.Constraints.Max.X = min(room-gtx.Dp(12), gtx.Dp(220))
				m := op.Record(gtx.Ops)
				who := a.account(gtx, 12)
				call := m.Stop()
				defer op.Offset(image.Pt(d.Size.X+room-who.Size.X, (d.Size.Y-who.Size.Y)/2)).Push(gtx.Ops).Pop()
				call.Add(gtx.Ops)
			}
			return d
		})
	})
}

// sideBar is the navigation when the user puts it on the left or right.
func (a *App) sideBar(gtx layout.Context) layout.Dimensions {
	t, size := a.theme, gtx.Constraints.Max
	fill(gtx, alpha(obsidian, opacity(0xe0)), image.Rectangle{Max: size})
	gtx.Constraints.Min.Y = 0
	y := gtx.Dp(80)
	head := gtx
	defer op.Offset(image.Point{}).Push(gtx.Ops).Pop()
	pad(18, 18, func(gtx layout.Context) layout.Dimensions {
		return row(gtx, layout.Rigid(agave(28, gold)), gap(10), layout.Rigid(wordmark(white)))
	})(head)
	mark := y
	for i := range a.tabs {
		c, fg, active := a.tab(gtx, i)
		off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		d := c.layout(gtx, lang.T(tabs[i].name), pad(10, 20, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(tabs[i].icon.layout(20, fg)), gap(14), layout.Flexed(1, t.strong(17, fg, lang.T(tabs[i].name))))
		}))
		off.Pop()
		if active {
			mark = y
		}
		y += d.Size.Y
	}
	m := op.Record(gtx.Ops)
	who := a.account(gtx, 20)
	call := m.Stop()
	low := op.Offset(image.Pt(0, size.Y-who.Size.Y-gtx.Dp(12))).Push(gtx.Ops)
	call.Add(gtx.Ops)
	low.Pop()
	at := int(a.marks[2].to(gtx, float32(mark), 20))
	tall := (y - gtx.Dp(80)) / len(a.tabs)
	sheet(gtx, gold, image.Rect(0, at+tall/4, gtx.Dp(3), at+tall-tall/4))
	return layout.Dimensions{Size: size}
}

// toast is a message that slides in from below, clear of buttons.
type toast struct {
	text  string
	bad   bool
	since time.Time
	slide glide
	close clickable

	action string // what the button says, if it has one. It stays then
	do     func()
	button clickable

	tall int // with the space around it, in the last frame
}

const toastTime = 6 * time.Second

func (a *App) layoutToast(gtx layout.Context, rest, panel image.Rectangle) {
	n, t := &a.toast, a.theme
	if n.action != "" && n.button.Clicked(gtx) { // first, as it is a click on the message too
		do := n.do
		a.toast = toast{}
		do()
	}
	if n.close.Clicked(gtx) {
		n.text = ""
	}
	if n.text == "" {
		return
	}
	hidden := float32(gtx.Dp(220))
	if n.since.IsZero() {
		n.since = gtx.Now
		n.slide.to(gtx, hidden, 1) // start outside the window
	}
	target := float32(0)
	if !n.bad && n.action == "" {
		switch left := toastTime - gtx.Now.Sub(n.since); {
		case left > 0:
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(left)})
		case n.slide.at == hidden:
			n.text = ""
			return
		default:
			target = hidden
		}
	}
	y := n.slide.to(gtx, target, 11)

	mark := agave(24, gold)
	if n.bad {
		mark = iconClose.layout(24, blush)
	}
	w := gtx.Dp(360)
	window := gtx.Constraints.Max
	right := rest.Max.X - gtx.Dp(20)
	if !panel.Empty() && a.settings.Panel != "left" {
		right = panel.Min.X - gtx.Dp(20)
	}
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, window.Y)}
	m := op.Record(gtx.Ops)
	d := n.close.layout(gtx, lang.T("Dismiss message"), func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			sheet(gtx, pebble, image.Rectangle{Max: gtx.Constraints.Min})
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}, pad(14, 16, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(mark), gap(14),
				layout.Flexed(1, t.lines(5, body, medium, white, n.text)),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if n.action == "" {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return t.button(gtx, &n.button, gold, nil, n.action)
					})
				}))
		}))
	})
	call := m.Stop()
	if tall := d.Size.Y + gtx.Dp(32); n.tall != tall {
		n.tall = tall
		gtx.Execute(op.InvalidateCmd{})
	}
	defer op.Offset(image.Pt(right-w, window.Y-d.Size.Y-gtx.Dp(20)+int(y))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

// dialogFace is a little lighter than what lies behind dialogs and menus.
var dialogFace = rgb(0x241e2d)

// showModal opens a dialog in the middle of the window.
func (a *App) showModal(w layout.Widget) {
	a.modal, a.modalAt, a.awaited = w, nil, nil
	a.pop.from(100)
}

// showMenu opens a menu where the mouse is.
func (a *App) showMenu(w layout.Widget) {
	at := a.backdrop.mouse.Round()
	a.modal, a.modalAt, a.awaited = w, &at, nil
	a.pop.from(60)
}

// pickFrom opens a menu to choose one of the names.
func (a *App) pickFrom(names []string, chosen int, do func(i int)) {
	clicks := make([]clickable, len(names))
	list := new(widget.List)
	list.ScrollTo(max(chosen-3, 0))
	a.showMenu(func(gtx layout.Context) layout.Dimensions {
		for i := range clicks {
			if clicks[i].Clicked(gtx) {
				a.modal = nil
				do(i)
				gtx.Execute(op.InvalidateCmd{})
			}
		}
		gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(400))
		return width(a.theme.fit(230), func(gtx layout.Context) layout.Dimensions {
			return a.theme.list(gtx, list, len(names), func(gtx layout.Context, i int) layout.Dimensions {
				mark := new(icon) // empty
				if i == chosen {
					mark = &iconCheck
				}
				return a.theme.actionRow(gtx, &clicks[i], action{name: names[i], icon: mark})
			})
		})(gtx)
	})
}

// layoutModal draws the dialog. Escape or a click outside closes it.
func (a *App) layoutModal(gtx layout.Context) {
	closing := pressed(gtx, key.NameEscape) != ""
	for {
		e, ok := gtx.Event(pointer.Filter{Target: &a.modalArea.outside, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := e.(pointer.Event); ok {
			closing = true
		}
	}
	if closing {
		a.modal = nil
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &a.modalArea.outside)
	area.Pop()
	window, inset := gtx.Constraints.Max, unit.Dp(24)
	if a.modalAt != nil {
		inset = 6
	} else {
		paint.Fill(gtx.Ops, alpha(hollow, 0xb0))
	}
	gtx.Constraints.Min = image.Point{}
	m := op.Record(gtx.Ops)
	d := layout.UniformInset(inset).Layout(gtx, a.modal)
	call := m.Stop()
	at := window.Sub(d.Size).Div(2)
	if a.modalAt != nil { // keep the menu inside the window
		at = image.Pt(min(a.modalAt.X, window.X-d.Size.X), min(a.modalAt.Y, window.Y-d.Size.Y))
	}
	defer op.Offset(at).Push(gtx.Ops).Pop()
	grown := op.Record(gtx.Ops)
	sheet(gtx, dialogFace, image.Rectangle{Max: d.Size})
	if buttonStyle == "outline" { // or it could not be told from a dark window
		hairline(gtx, alpha(mist, 0x90), image.Rectangle{Max: d.Size})
	}
	// The dialog has its own area so that clicks on it stay inside.
	inside := clip.Rect{Max: d.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &a.modalArea.inside)
	call.Add(gtx.Ops)
	inside.Pop()
	scaled(gtx, d.Size, 1-a.pop.to(gtx, 0, 18)*0.001, grown.Stop())
}

// ask opens a question before something is removed.
func (a *App) ask(head, detail, no, yes string, do func()) {
	a.showModal(func(gtx layout.Context) layout.Dimensions {
		if a.no.Clicked(gtx) {
			a.modal = nil
		}
		if a.yes.Clicked(gtx) {
			a.modal = nil
			do()
		}
		return a.dialog(gtx, head, detail, &a.no, no, &a.yes, brick, yes)
	})
}

// dialog draws a question with two answers.
func (a *App) dialog(gtx layout.Context, head, detail string, no *clickable, noText string, yes *clickable, face color.NRGBA, yesText string) layout.Dimensions {
	t := a.theme
	return width(420, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(t.strongs(text.Start, 3, heading, white, head)),
			gap(8),
			layout.Rigid(t.lines(0, body, regular, mist, detail)),
			gap(20),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return row(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, no, stone, nil, noText) }),
						gap(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, yes, face, nil, yesText) }))
				})
			}),
		)
	})(gtx)
}
