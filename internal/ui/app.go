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
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/froyln/tequila-launcher/internal/core"
)

type page int

const (
	pagePlay page = iota
	pageInstances
	pageDiscover
	pageSettings
	pageCount // the pages above have a tab
	pageCreate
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
	create   *createForm

	// modal, when set, is drawn above everything and takes all input.
	modal     layout.Widget
	modalArea struct{ outside, inside int }

	notice      string
	noticeBad   bool
	noticeClose clickable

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
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			if a.settings.Selected != a.library.selected {
				a.settings.Selected = a.library.selected
				a.saveSettings()
			}
			return e.Err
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

func (a *App) say(msg string)  { a.notice, a.noticeBad = msg, false }
func (a *App) fail(msg string) { a.notice, a.noticeBad = msg, true }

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
	if a.modal != nil {
		base = gtx.Disabled()
	}
	a.layoutBackdrop(gtx)
	column(base,
		layout.Rigid(a.topBar),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch a.page {
			case pageInstances:
				return a.library.layoutAll(gtx, a)
			case pageDiscover:
				return a.discover.layout(gtx, a)
			case pageSettings:
				return a.prefs.layout(gtx, a)
			case pageCreate:
				return a.create.layout(gtx)
			}
			return a.library.layoutPlay(gtx, a)
		}),
		layout.Rigid(a.noticeBar),
	)
	if a.modal != nil {
		a.layoutModal(gtx)
	}
	return layout.Dimensions{Size: size}
}

// backdrop is the world that fills the window. Changing it blends the old
// picture into the new one.
type backdrop struct {
	now, old paint.ImageOp
	changed  time.Time
}

const blend = 280 * time.Millisecond

func (a *App) layoutBackdrop(gtx layout.Context) {
	size := gtx.Constraints.Max
	want, keep := world{scene: "agave", seed: 1}, true
	if it := a.library.current(); it != nil {
		want = it.world
	}
	if a.page == pageCreate {
		want, keep = a.create.world(), false
	}
	b := &a.backdrop
	if a.library.loaded {
		if p := a.view(want, keep); p != nil && p.img != b.now {
			b.old, b.now, b.changed = b.now, p.img, gtx.Now
		}
	}
	fill(gtx, obsidian, image.Rectangle{Max: size})
	t := float32(gtx.Now.Sub(b.changed)) / float32(blend)
	if t < 1 {
		cover(gtx, b.old, size)
		o := paint.PushOpacity(gtx.Ops, t)
		cover(gtx, b.now, size)
		o.Pop()
		gtx.Execute(op.InvalidateCmd{})
	} else {
		b.old = paint.ImageOp{}
		cover(gtx, b.now, size)
	}

	all := image.Rectangle{Max: size}
	switch a.page {
	case pagePlay: // dark only where there is text
		fade(gtx, alpha(hollow, 0xf4), all, image.Pt(0, size.Y*4/5), image.Pt(size.X/2, size.Y/4))
		fade(gtx, alpha(hollow, 0xd0), all, image.Pt(0, size.Y), image.Pt(0, size.Y/2))
	case pageCreate:
	default:
		fill(gtx, alpha(hollow, 0xb4), all)
	}
	fade(gtx, alpha(hollow, 0xf0), all, image.Point{}, image.Pt(0, gtx.Dp(130)))
}

func (a *App) goTo(p page) {
	a.page = p
	a.create = nil
}

func (a *App) topBar(gtx layout.Context) layout.Dimensions {
	t := a.theme
	names := [pageCount]string{"Play", "Instances", "Discover", "Settings"}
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
				active := a.page == page(i) || a.page == pageCreate && page(i) == pageInstances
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

func (a *App) noticeBar(gtx layout.Context) layout.Dimensions {
	if a.noticeClose.Clicked(gtx) {
		a.notice = ""
	}
	if a.notice == "" {
		return layout.Dimensions{}
	}
	c := white
	if a.noticeBad {
		c = blush
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		fill(gtx, obsidian, image.Rectangle{Max: gtx.Constraints.Min})
		return layout.Dimensions{Size: gtx.Constraints.Min}
	}, pad(8, 24, func(gtx layout.Context) layout.Dimensions {
		return row(gtx,
			layout.Flexed(1, a.theme.lines(3, body, regular, c, a.notice)), gap(16),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.theme.iconButton(gtx, &a.noticeClose, &iconClose, "Dismiss message")
			}))
	}))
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
	paint.Fill(gtx.Ops, alpha(hollow, 0xb0))

	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		m := op.Record(gtx.Ops)
		d := layout.UniformInset(24).Layout(gtx, a.modal)
		call := m.Stop()
		bevel(gtx, obsidian, d.Size, false)
		// The dialog has its own area so that clicks on it stay inside.
		defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, &a.modalArea.inside)
		call.Add(gtx.Ops)
		return d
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
