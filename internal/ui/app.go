// Package ui draws the launcher's window. All state in this package belongs
// to the window goroutine; other goroutines hand results over through async.
package ui

import (
	"image"
	"image/color"
	"io"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/core"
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
)

// App is the state of the whole window.
type App struct {
	dir      core.Dir
	settings core.Settings
	theme    *theme
	page     page
	tabs     [pageCount]clickable

	worlds   pictures // painted here
	web      pictures // downloaded
	local    pictures // the user's own files
	viewSize image.Point
	backdrop backdrop

	library  library
	skins    skins
	shots    shots
	discover discover
	prefs    prefs
	form     *instanceForm

	// modal, when set, is drawn above everything and takes all input.
	modal     layout.Widget
	pop       glide // makes a new dialog grow into place
	no, yes   clickable
	modalArea struct{ outside, inside int }
	modalAt   *image.Point // set for a menu, which opens at the mouse

	toast   toast
	enter   glide    // slides a page in
	slide   glide    // how far the panel is open, in percent
	slideOn page     // the page whose panel that is
	marks   [3]glide // position and size of the mark on the current tab
	values  map[string]any
	pick    func() (io.ReadCloser, error) // asks the user for a PNG file

	invalidate func()
	mu         sync.Mutex
	queue      []func()
}

func newApp(dir core.Dir, invalidate func()) (*App, error) {
	th, err := newTheme()
	if err != nil {
		return nil, err
	}
	a := &App{dir: dir, theme: th, invalidate: invalidate, viewSize: image.Pt(1600, 900)}
	a.worlds = pictures{app: a, workers: 1, budget: 20 << 20}
	a.web = pictures{app: a, workers: 6, budget: 16 << 20}
	a.local = pictures{app: a, workers: 2, budget: 20 << 20}
	a.values = map[string]any{}
	s, err := dir.LoadSettings()
	a.settings = s
	a.library.selected = s.Selected
	if err != nil {
		a.fail("Your settings could not be read, so the defaults are in use. " + err.Error())
	}
	a.library.reload(a)
	return a, nil
}

// Run opens the window and returns when it is closed.
func Run(dir core.Dir) error {
	w := new(app.Window)
	w.Option(app.Title("Tequila"), app.Size(1180, 740), app.MinSize(960, 620))
	a, err := newApp(dir, w.Invalidate)
	if err != nil {
		return err
	}
	files := explorer.NewExplorer(w)
	a.pick = func() (io.ReadCloser, error) { return files.ChooseFile(".png") }
	var ops op.Ops
	focused := true
	for {
		ev := w.Event()
		files.ListenEvents(ev)
		switch e := ev.(type) {
		case app.DestroyEvent:
			if a.settings.Selected != a.library.selected {
				a.settings.Selected = a.library.selected
				a.saveSettings()
			}
			return e.Err
		case app.ConfigEvent:
			// The user may have changed files while in another program.
			if e.Config.Focused && !focused {
				a.refresh()
			}
			focused = e.Config.Focused
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			a.layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

// refresh reads again what the user may have changed outside the launcher.
func (a *App) refresh() {
	a.library.reload(a)
	switch a.page {
	case pageSkins:
		a.skins.reload(a)
	case pageShots:
		a.shots.reload(a)
	}
}

// async runs work on its own goroutine. The function it returns, if any, runs
// on the window goroutine before the next frame and may change the state.
func (a *App) async(work func() func()) {
	go func() {
		done := work()
		if done == nil {
			return
		}
		a.mu.Lock()
		a.queue = append(a.queue, done)
		a.mu.Unlock()
		a.invalidate()
	}()
}

// say shows a message that goes away by itself. fail shows one that stays
// until it is dismissed.
func (a *App) say(msg string)  { a.toast = toast{text: msg} }
func (a *App) fail(msg string) { a.toast = toast{text: msg, bad: true} }

func (a *App) saveSettings() {
	if err := a.dir.SaveSettings(a.settings); err != nil {
		a.fail("Your settings could not be saved. " + err.Error())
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
			return func() { a.fail("Could not open " + target + ". " + err.Error()) }
		}
		return nil
	})
}

// panelWidth is the column beside a page that shows what is selected.
const (
	panelWidth = unit.Dp(340)
	navWidth   = unit.Dp(190)
)

// panelWanted reports whether the page has something to show in a panel.
func (a *App) panelWanted(now time.Time) bool {
	switch a.page {
	case pageLibrary:
		return a.settings.Panel != "hidden" && a.library.current() != nil && !now.Before(a.library.openAt)
	case pageSkins:
		return a.skins.selected != ""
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

// arrange divides the window as the user has set it. The panel is empty when
// nothing is selected, so the page gets its room. The page gives way before
// the panel slides in and waits until it has left, so they never overlap.
func (a *App) arrange(gtx layout.Context) (nav, rest, panel image.Rectangle) {
	rest = image.Rectangle{Max: gtx.Constraints.Max}
	switch n := gtx.Dp(navWidth); a.settings.Tabs {
	case "left":
		nav, rest.Min.X = image.Rect(0, 0, n, rest.Max.Y), n
	case "right":
		nav, rest.Max.X = image.Rect(rest.Max.X-n, 0, rest.Max.X, rest.Max.Y), rest.Max.X-n
	}
	if a.slide.at > 0 {
		panel = rest
		if a.settings.Panel == "left" {
			panel.Max.X = panel.Min.X + gtx.Dp(panelWidth)
		} else {
			panel.Min.X = panel.Max.X - gtx.Dp(panelWidth)
		}
	}
	return nav, rest, panel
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
	base := gtx
	a.theme.covered = a.modal != nil
	if a.modal != nil {
		base = gtx.Disabled()
	}
	// The whole window reports the pointer, for the backdrop's depth.
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &a.backdrop.tag)
	a.movePanel(gtx)
	nav, rest, panel := a.arrange(gtx)
	// The panel is a column of its own from top to bottom. Tabs and page share
	// what is left.
	page := rest
	if !panel.Empty() {
		if panel.Min.X == rest.Min.X {
			page.Min.X = panel.Max.X
		} else {
			page.Max.X = panel.Min.X
		}
	}
	// While it slides, the panel is drawn partly beyond the edge.
	seen := panel
	if off := int(float32(panel.Dx()) * (1 - a.slide.at/100)); panel.Min.X == rest.Min.X {
		seen = seen.Sub(image.Pt(off, 0))
	} else {
		seen = seen.Add(image.Pt(off, 0))
	}
	a.layoutBackdrop(gtx, seen, rest)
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
		slide := op.Offset(image.Pt(0, int(a.enter.to(gtx, 0, 16)))).Push(gtx.Ops)
		within(base, page, a.layoutPage)
		slide.Pop()
		if !panel.Empty() {
			edge := clip.Rect(rest).Push(gtx.Ops)
			within(base, seen, a.layoutPanel)
			edge.Pop()
		}
		if a.page == pageLibrary {
			a.library.catchSecond(base, a)
		}
	}
	a.layoutToast(gtx, rest, panel)
	if a.modal != nil {
		a.theme.covered = false
		a.layoutModal(gtx)
	}
	area.Pop()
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
	}
	return a.library.layout(gtx, a)
}

func (a *App) layoutPanel(gtx layout.Context) layout.Dimensions {
	if a.page == pageSkins {
		return a.skins.layoutPanel(gtx, a)
	}
	return a.library.layoutPanel(gtx, a)
}

// backdrop is the world that fills the window. Changing it blends the old
// picture into the new one, and it shifts a little as the mouse moves.
type backdrop struct {
	now, old *picture
	changed  time.Time
	last     world
	tag      struct{ _ byte } // event tag for the pointer
	mouse    f32.Point
	moved    bool // the mouse has been over the window
	x, y     glide
}

const (
	blend = 280 * time.Millisecond
	depth = 0.018 // how far the world may shift, as a part of the window
)

// layoutBackdrop draws the world: in focus inside sharp, as far as that lies
// within the given bounds, and blurred elsewhere.
func (a *App) layoutBackdrop(gtx layout.Context, sharp, bounds image.Rectangle) {
	size := gtx.Constraints.Max
	b := &a.backdrop
	for {
		// Releases matter although nothing is done with them: Gio can lose one that
		// nobody asked for, and would then ignore the next click.
		ev, ok := gtx.Event(pointer.Filter{Target: &b.tag, Kinds: pointer.Move | pointer.Press | pointer.Release})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			b.mouse, b.moved = e.Position, true
		}
	}
	// With nothing selected the last world stays.
	want, keep := b.last, true
	if it := a.library.current(); it != nil {
		want = it.world
	} else if want.scene == "" {
		want = world{scene: "agave", seed: 1}
	}
	b.last = want
	if a.page == pageForm {
		want, keep = a.form.world(), false
	}
	if a.library.loaded {
		if p := a.view(want, keep); p != nil && p != b.now {
			b.old, b.now, b.changed = b.now, p, gtx.Now
		}
	}
	// The form shows a world everywhere, other pages only in their panel. The
	// rest of the window just hints at it.
	all := image.Rectangle{Max: size}
	if a.page == pageForm {
		sharp = all
	}
	var move f32.Point
	if b.moved && !sharp.Empty() && !a.settings.Still {
		reach := depth * float32(size.X)
		move.X = b.x.to(gtx, (1-2*b.mouse.X/float32(size.X))*reach, 5)
		move.Y = b.y.to(gtx, (1-2*b.mouse.Y/float32(size.Y))*reach*0.5, 5)
	}
	draw := func(p *picture) {
		if p == nil {
			return
		}
		if sharp != all {
			cover(gtx, p.soft, size)
			fill(gtx, alpha(hollow, 0x98), all)
		}
		if !sharp.Empty() {
			defer clip.Rect(bounds).Push(gtx.Ops).Pop()
			defer op.Offset(sharp.Min).Push(gtx.Ops).Pop()
			focus := float32(landmark)
			if sharp == all {
				focus = 0.5
			}
			coverAt(gtx, p.img, sharp.Size(), focus, 1+2*depth, move)
		}
	}
	fill(gtx, obsidian, all)
	if t := float32(gtx.Now.Sub(b.changed)) / float32(blend); t < 1 && !calm(gtx) {
		draw(b.old)
		o := paint.PushOpacity(gtx.Ops, t)
		draw(b.now)
		o.Pop()
		gtx.Execute(op.InvalidateCmd{})
	} else {
		b.old = nil
		draw(b.now)
	}
	if !sharp.Empty() && sharp != all { // dark behind the details
		edge := clip.Rect(bounds).Push(gtx.Ops)
		fade(gtx, alpha(hollow, 0xf0), sharp, image.Pt(0, size.Y-gtx.Dp(250)), image.Pt(0, size.Y-gtx.Dp(480)))
		w := gtx.Dp(px)
		fill(gtx, hollow, image.Rect(sharp.Min.X-w, 0, sharp.Min.X, size.Y))
		fill(gtx, hollow, image.Rect(sharp.Max.X, 0, sharp.Max.X+w, size.Y))
		edge.Pop()
	}
	if a.settings.Tabs == "top" {
		for _, r := range []image.Rectangle{
			image.Rect(0, 0, sharp.Min.X, size.Y), image.Rect(sharp.Max.X, 0, size.X, size.Y),
		} {
			if sharp == all { // the form has no panel, so the tabs lie on its world
				r = all
			}
			fade(gtx, alpha(hollow, 0xf0), r, image.Point{}, image.Pt(0, gtx.Dp(110)))
			if sharp == all {
				break
			}
		}
	}
}

func (a *App) goTo(p page) {
	if p != a.page {
		a.enter.from(18)
	}
	a.page, a.form = p, nil
	switch p {
	case pageSkins:
		a.skins.reload(a)
	case pageShots:
		a.shots.reload(a)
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
		a.goTo(page(i))
		gtx.Execute(op.InvalidateCmd{})
	}
	active = a.page == page(i) || a.page == pageForm && page(i) == pageLibrary
	fg = rgb(0xe6e0ef)
	if active || c.Hovered() {
		fg = white
	}
	return c, fg, active
}

// topBar draws the tabs above the page. With the panel on the left they keep
// to the right, so that they stay put when it comes and goes.
func (a *App) topBar(gtx layout.Context, window int) layout.Dimensions {
	t := a.theme
	side := layout.W
	if a.settings.Panel == "left" {
		side = layout.E
	}
	return layout.Inset{Top: 14, Left: 24, Right: 12, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return side.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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
				put(iconAgave.layout(36, gold)), space(10),
			}
			if window >= gtx.Dp(1100) { // a small window needs the room for the tabs
				children = append(children, put(t.pixel(34, white, "Tequila")), space(24))
			}
			for i := range a.tabs {
				children = append(children, put(func(gtx layout.Context) layout.Dimensions {
					c, fg, active := a.tab(gtx, i)
					d := c.layout(gtx, tabs[i].name, pad(10, 12, t.pixel(24, fg, tabs[i].name)))
					if active {
						in := gtx.Dp(12)
						mark = image.Rect(x+in, d.Size.Y-gtx.Dp(2*px), x+d.Size.X-in, d.Size.Y)
					}
					return d
				}))
			}
			d := row(gtx, children...)
			left, right := a.marks[0].to(gtx, float32(mark.Min.X), 20), a.marks[1].to(gtx, float32(mark.Max.X), 20)
			fill(gtx, gold, image.Rect(int(left), mark.Min.Y, int(right), mark.Max.Y))
			return d
		})
	})
}

// sideBar is the navigation when the user puts it on the left or right.
func (a *App) sideBar(gtx layout.Context) layout.Dimensions {
	t, size := a.theme, gtx.Constraints.Max
	fill(gtx, alpha(obsidian, 0xe0), image.Rectangle{Max: size})
	gtx.Constraints.Min.Y = 0
	y := gtx.Dp(80)
	head := gtx
	defer op.Offset(image.Point{}).Push(gtx.Ops).Pop()
	pad(18, 18, func(gtx layout.Context) layout.Dimensions {
		return row(gtx, layout.Rigid(iconAgave.layout(36, gold)), gap(10), layout.Rigid(t.pixel(32, white, "Tequila")))
	})(head)
	mark := y
	for i := range a.tabs {
		c, fg, active := a.tab(gtx, i)
		off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		d := c.layout(gtx, tabs[i].name, pad(10, 20, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(tabs[i].icon.layout(18, gold)), gap(14), layout.Flexed(1, t.pixel(24, fg, tabs[i].name)))
		}))
		off.Pop()
		if active {
			mark = y
		}
		y += d.Size.Y
	}
	at := int(a.marks[2].to(gtx, float32(mark), 20))
	fill(gtx, gold, image.Rect(0, at, gtx.Dp(2*px), at+(y-gtx.Dp(80))/len(a.tabs)))
	return layout.Dimensions{Size: size}
}

// toast is a message that slides in from below, clear of buttons.
type toast struct {
	text  string
	bad   bool
	since time.Time
	slide glide
	close clickable
}

const toastTime = 6 * time.Second

func (a *App) layoutToast(gtx layout.Context, rest, panel image.Rectangle) {
	n, t := &a.toast, a.theme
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
	if !n.bad {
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

	mark, ic := gold, &iconAgave
	if n.bad {
		mark, ic = blush, &iconClose
	}
	w := gtx.Dp(360)
	window := gtx.Constraints.Max
	right := rest.Max.X - gtx.Dp(20)
	if panel.Max.X == rest.Max.X {
		right = panel.Min.X - gtx.Dp(20)
	}
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, window.Y)}
	m := op.Record(gtx.Ops)
	d := n.close.layout(gtx, "Dismiss message", func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			bevel(gtx, obsidian, gtx.Constraints.Min, false)
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}, pad(14, 16, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Rigid(ic.layout(24, mark)), gap(14),
				layout.Flexed(1, t.lines(5, body, medium, white, n.text)))
		}))
	})
	call := m.Stop()
	defer op.Offset(image.Pt(right-w, window.Y-d.Size.Y-gtx.Dp(20)+int(y))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

// showModal opens a dialog in the middle of the window.
func (a *App) showModal(w layout.Widget) {
	a.modal, a.modalAt = w, nil
	a.pop.from(100)
}

// showMenu opens a menu where the mouse is.
func (a *App) showMenu(w layout.Widget) {
	at := a.backdrop.mouse.Round()
	a.modal, a.modalAt = w, &at
	a.pop.from(60)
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
		inset = px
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
	bevel(gtx, obsidian, d.Size, false)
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
		return a.dialog(gtx, head, detail, &a.no, no, &a.yes, yes)
	})
}

// dialog draws a question with two answers.
func (a *App) dialog(gtx layout.Context, head, detail string, no *clickable, noText string, yes *clickable, yesText string) layout.Dimensions {
	t := a.theme
	return width(420, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(t.pixels(3, heading, white, head)),
			gap(8),
			layout.Rigid(t.lines(0, body, regular, mist, detail)),
			gap(20),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return row(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, no, stone, nil, noText) }),
						gap(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, yes, brick, nil, yesText) }))
				})
			}),
		)
	})(gtx)
}

// header draws the title of a page with its controls on the right.
func (a *App) header(gtx layout.Context, name string, controls ...layout.FlexChild) layout.Dimensions {
	children := append([]layout.FlexChild{
		layout.Flexed(1, a.theme.pixel(title, white, name)),
	}, controls...)
	// The spacer keeps the height the same with and without controls.
	return row(gtx, append(children, layout.Rigid(layout.Spacer{Height: 44}.Layout))...)
}
