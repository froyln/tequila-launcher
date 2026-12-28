// Package ui draws the launcher's window. All state in this package belongs
// to the window goroutine; other goroutines hand results over through async.
package ui

import (
	"image"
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

	"github.com/froyln/tequila-launcher/internal/core"
)

type page int

const (
	pageLibrary page = iota
	pageDiscover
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
	viewSize image.Point
	backdrop backdrop

	library  library
	discover discover
	prefs    prefs
	form     *instanceForm

	// modal, when set, is drawn above everything and takes all input.
	modal     layout.Widget
	modalArea struct{ outside, inside int }
	modalAt   *image.Point // set for a menu, which opens at the mouse

	toast toast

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
	var ops op.Ops
	focused := true
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			if a.settings.Selected != a.library.selected {
				a.settings.Selected = a.library.selected
				a.saveSettings()
			}
			return e.Err
		case app.ConfigEvent:
			// The user may have changed files while in another program.
			if e.Config.Focused && !focused {
				a.library.reload(a)
			}
			focused = e.Config.Focused
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			a.layout(gtx)
			e.Frame(gtx.Ops)
		}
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

	size := gtx.Constraints.Max
	base := gtx
	a.theme.covered = a.modal != nil
	if a.modal != nil {
		base = gtx.Disabled()
	}
	// The whole window reports the pointer, for the backdrop's depth.
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &a.backdrop.tag)
	a.layoutBackdrop(gtx)
	column(base,
		layout.Rigid(a.topBar),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch a.page {
			case pageDiscover:
				return a.discover.layout(gtx, a)
			case pageSettings:
				return a.prefs.layout(gtx, a)
			case pageForm:
				return a.form.layout(gtx)
			}
			return a.library.layout(gtx, a)
		}),
	)
	a.layoutToast(gtx)
	if a.modal != nil {
		a.theme.covered = false
		a.layoutModal(gtx)
	}
	area.Pop()
	return layout.Dimensions{Size: size}
}

// backdrop is the world that fills the window. Changing it blends the old
// picture into the new one, and it shifts a little as the mouse moves.
type backdrop struct {
	now, old *picture
	changed  time.Time
	tag      struct{ _ byte } // event tag for the pointer
	mouse    f32.Point
	moved    bool // the mouse has been over the window
	x, y     glide
}

const (
	blend = 280 * time.Millisecond
	depth = 0.018 // how far the world may shift, as a part of the window
)

func (a *App) layoutBackdrop(gtx layout.Context) {
	size := gtx.Constraints.Max
	b := &a.backdrop
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &b.tag, Kinds: pointer.Move | pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			b.mouse, b.moved = e.Position, true
		}
	}
	want, keep := world{scene: "agave", seed: 1}, true
	if it := a.library.current(); it != nil {
		want = it.world
	}
	if a.page == pageForm {
		want, keep = a.form.world(), false
	}
	if a.library.loaded {
		if p := a.view(want, keep); p != nil && p != b.now {
			b.old, b.now, b.changed = b.now, p, gtx.Now
		}
	}
	// The page for an instance shows its world everywhere, the library only
	// behind the selected one, and the others just hint at it.
	all := image.Rectangle{Max: size}
	sharp := image.Rectangle{}
	switch a.page {
	case pageLibrary:
		sharp = image.Rect(size.X-gtx.Dp(posterWidth), 0, size.X, size.Y)
	case pageForm:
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
			defer op.Offset(sharp.Min).Push(gtx.Ops).Pop()
			focus := float32(landmark)
			if sharp == all {
				focus = 0.5
			}
			coverAt(gtx, p.img, sharp.Size(), focus, 1+2*depth, move)
		}
	}
	fill(gtx, obsidian, all)
	if t := float32(gtx.Now.Sub(b.changed)) / float32(blend); t < 1 {
		draw(b.old)
		o := paint.PushOpacity(gtx.Ops, t)
		draw(b.now)
		o.Pop()
		gtx.Execute(op.InvalidateCmd{})
	} else {
		b.old = nil
		draw(b.now)
	}
	if a.page == pageLibrary { // dark behind the details
		fade(gtx, alpha(hollow, 0xf0), sharp, image.Pt(0, size.Y-gtx.Dp(250)), image.Pt(0, size.Y-gtx.Dp(480)))
		fill(gtx, hollow, image.Rect(sharp.Min.X-gtx.Dp(px), 0, sharp.Min.X, size.Y))
	}
	top := all
	if a.page == pageLibrary {
		top.Max.X = sharp.Min.X
	}
	fade(gtx, alpha(hollow, 0xf0), top, image.Point{}, image.Pt(0, gtx.Dp(130)))
}

func (a *App) goTo(p page) {
	a.page = p
	a.form = nil
}

func (a *App) topBar(gtx layout.Context) layout.Dimensions {
	t := a.theme
	names := [pageCount]string{"Instances", "Discover", "Settings"}
	for i := range a.tabs {
		if a.tabs[i].Clicked(gtx) {
			a.goTo(page(i))
		}
	}
	return layout.Inset{Top: 14, Left: 24, Right: 24, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(iconAgave.layout(36, gold)), gap(10),
			layout.Rigid(t.pixel(34, white, "Tequila")), gap(36),
		}
		for i := range a.tabs {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				c := &a.tabs[i]
				active := a.page == page(i) || a.page == pageForm && page(i) == pageLibrary
				fg := rgb(0xe6e0ef)
				if active || c.Hovered() {
					fg = white
				}
				return c.layout(gtx, names[i], func(gtx layout.Context) layout.Dimensions {
					d := pad(10, 14, t.pixel(24, fg, names[i]))(gtx)
					if active {
						in, h := gtx.Dp(14), gtx.Dp(2*px)
						fill(gtx, gold, image.Rect(in, d.Size.Y-h, d.Size.X-in, d.Size.Y))
					}
					return d
				})
			}))
		}
		return row(gtx, children...)
	})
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

func (a *App) layoutToast(gtx layout.Context) {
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
	right := gtx.Dp(20)
	if a.page == pageLibrary {
		right += gtx.Dp(posterWidth)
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
	defer op.Offset(image.Pt(window.X-w-right, window.Y-d.Size.Y-gtx.Dp(20)+int(y))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

// showModal opens a dialog in the middle of the window.
func (a *App) showModal(w layout.Widget) { a.modal, a.modalAt = w, nil }

// showMenu opens a menu where the mouse is.
func (a *App) showMenu(w layout.Widget) {
	at := a.backdrop.mouse.Round()
	a.modal, a.modalAt = w, &at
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
	bevel(gtx, obsidian, d.Size, false)
	// The dialog has its own area so that clicks on it stay inside.
	defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &a.modalArea.inside)
	call.Add(gtx.Ops)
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
