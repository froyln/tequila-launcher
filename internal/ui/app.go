// Package ui draws the launcher's window. All state in this package belongs
// to the window goroutine; other goroutines hand results over through async.
package ui

import (
	"context"
	"image"
	"os/exec"
	"runtime"
	"sync"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/froyln/tequila-launcher/internal/core"
)

type view int

const (
	viewLibrary view = iota
	viewDiscover
	viewSettings
	viewCount
)

// App is the state of the whole window.
type App struct {
	dir      core.Dir
	settings core.Settings
	theme    *theme
	view     view
	nav      [viewCount]clickable
	icons    iconCache

	library  library
	discover discover
	prefs    prefs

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
	a := &App{dir: dir, theme: th, invalidate: invalidate}
	a.icons.app = a
	s, err := dir.LoadSettings()
	a.settings = s
	if err != nil {
		a.fail("Your settings could not be read, so the defaults are in use. " + err.Error())
	}
	a.library.reload(a)
	return a, nil
}

// Run opens the window and returns when it is closed.
func Run(dir core.Dir) error {
	w := new(app.Window)
	w.Option(app.Title("Tequila"), app.Size(1120, 720), app.MinSize(860, 560))
	a, err := newApp(dir, w.Invalidate)
	if err != nil {
		return err
	}
	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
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
		if err := exec.CommandContext(context.Background(), name, args...).Run(); err != nil {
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
	a.icons.nextFrame()

	fill(gtx, agave, gtx.Constraints.Max, 0)
	base := gtx
	if a.modal != nil {
		base = gtx.Disabled()
	}
	layout.Flex{}.Layout(base,
		layout.Rigid(width(188, a.sidebar)),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					switch a.view {
					case viewDiscover:
						return a.discover.layout(gtx, a)
					case viewSettings:
						return a.prefs.layout(gtx, a)
					}
					return a.library.layout(gtx, a)
				}),
				layout.Rigid(a.noticeBar),
			)
		}),
	)
	if a.modal != nil {
		a.layoutModal(gtx)
	}
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

func (a *App) sidebar(gtx layout.Context) layout.Dimensions {
	t := a.theme
	names := [viewCount]string{"Library", "Discover", "Settings"}
	icons := [viewCount]*icon{&iconLibrary, &iconSearch, &iconSettings}
	for i := range a.nav {
		if a.nav[i].Clicked(gtx) {
			a.view = view(i)
		}
	}
	gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
	return surface(gtx, field, 0, pad(20, 12, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(pad(0, 10, func(gtx layout.Context) layout.Dimensions {
				return row(gtx,
					layout.Rigid(iconAgave.layout(24, reposado)), gap(10),
					layout.Rigid(t.text(heading, semibold, salt, "Tequila")))
			})),
			gap(24),
		}
		for i := range a.nav {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				c, active := &a.nav[i], a.view == view(i)
				bg, fg, ic := field, ash, ash
				if active {
					bg, fg, ic = leaf, salt, reposado
				} else if c.Hovered() {
					fg, ic = salt, salt
				}
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return c.layout(gtx, names[i], radius, func(gtx layout.Context) layout.Dimensions {
					return surface(gtx, bg, radius, pad(9, 12, func(gtx layout.Context) layout.Dimensions {
						return row(gtx, layout.Rigid(icons[i].layout(12, ic)), gap(12),
							layout.Rigid(t.text(body, medium, fg, names[i])))
					}))
				})
			}), gap(4))
		}
		return column(gtx, children...)
	}))
}

func (a *App) noticeBar(gtx layout.Context) layout.Dimensions {
	if a.noticeClose.Clicked(gtx) {
		a.notice = ""
	}
	if a.notice == "" {
		return layout.Dimensions{}
	}
	c := salt
	if a.noticeBad {
		c = clay
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return surface(gtx, field, 0, pad(8, 24, func(gtx layout.Context) layout.Dimensions {
		return row(gtx,
			layout.Flexed(1, a.theme.lines(3, body, regular, c, a.notice)), gap(16),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.theme.iconButton(gtx, &a.noticeClose, &iconClose, "Dismiss message", false)
			}))
	}))
}

// layoutModal draws the dialog. Escape or a click outside closes it.
func (a *App) layoutModal(gtx layout.Context) {
	closing := escape(gtx)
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
	paint.Fill(gtx.Ops, scrim)

	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		m := op.Record(gtx.Ops)
		d := surface(gtx, agave, radius, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(24).Layout(gtx, a.modal)
		})
		call := m.Stop()
		// The dialog has its own area so that clicks on it stay inside.
		defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, &a.modalArea.inside)
		call.Add(gtx.Ops)
		outline(gtx, stem, d.Size, radius, 1)
		return d
	})
}

// header draws the title of a view with its controls on the right.
func (a *App) header(gtx layout.Context, name string, controls ...layout.FlexChild) layout.Dimensions {
	children := append([]layout.FlexChild{
		layout.Flexed(1, a.theme.text(title, semibold, salt, name)),
	}, controls...)
	// The spacer keeps the height the same with and without controls.
	children = append(children, layout.Rigid(layout.Spacer{Height: 40}.Layout))
	return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return row(gtx, children...)
	})
}

// sidePanel draws details beside a view.
func (a *App) sidePanel(d unit.Dp, w layout.Widget) layout.FlexChild {
	return layout.Rigid(width(d, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
		fill(gtx, field, image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y), 0)
		return layout.UniformInset(20).Layout(gtx, w)
	}))
}
