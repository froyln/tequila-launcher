package ui

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/launch"
)

// The ways a window can open.
const (
	windowDefault = iota
	windowSized
	windowFull
)

// tuning is the part of the form for Java and the game's window, which most
// people never need.
type tuning struct {
	java, options widget.Editor
	browse        clickable
	window        choice
	width, height widget.Editor
	repair        clickable
}

func (u *tuning) set(in *core.Instance) {
	for _, e := range []*widget.Editor{&u.java, &u.options, &u.width, &u.height} {
		e.SingleLine = true
	}
	for _, e := range []*widget.Editor{&u.width, &u.height} {
		e.Filter, e.MaxLen = "0123456789", 5
	}
	if in == nil {
		return
	}
	u.java.SetText(in.Java)
	u.options.SetText(in.JavaOptions)
	if in.Width > 0 {
		u.window.index = windowSized
		u.width.SetText(strconv.Itoa(in.Width))
		u.height.SetText(strconv.Itoa(in.Height))
	}
	if in.FullScreen {
		u.window.index = windowFull
	}
}

// get writes what was chosen into an instance, if it makes sense.
func (u *tuning) get(in *core.Instance) error {
	in.Java, in.JavaOptions = strings.TrimSpace(u.java.Text()), strings.TrimSpace(u.options.Text())
	if in.Java != "" {
		program, err := launch.FindJava(in.Java)
		if err != nil {
			return err
		}
		in.Java = program
	}
	in.Width, in.Height, in.FullScreen = 0, 0, u.window.index == windowFull
	if u.window.index == windowSized {
		in.Width, _ = strconv.Atoi(u.width.Text())
		in.Height, _ = strconv.Atoi(u.height.Text())
		if in.Width == 0 || in.Height == 0 {
			return errors.New(lang.T("the window needs a width and a height"))
		}
	}
	return nil
}

func (u *tuning) update(gtx layout.Context, f *instanceForm) {
	for _, e := range []*widget.Editor{&u.java, &u.options, &u.width, &u.height} {
		changed(gtx, e)
	}
	if u.window.update(gtx, 3) && u.window.index == windowSized && u.width.Len() == 0 {
		u.width.SetText("1280")
		u.height.SetText("720")
	}
	if u.browse.Clicked(gtx) {
		f.app.pickJava(func(path string) { u.java.SetText(path) })
	}
	if u.repair.Clicked(gtx) && f.old != nil {
		f.app.leave(func() {
			if it := f.app.library.instance(f.old.ID); it != nil && f.app.repair(it) {
				f.app.goTo(pageLibrary)
			}
		})
	}
}

func (u *tuning) layout(gtx layout.Context, f *instanceForm) layout.Dimensions {
	t := f.app.theme
	about := func(name, detail string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return column(gtx, layout.Rigid(t.strong(label, white, name)), gap(2),
				layout.Rigid(t.lines(0, small, regular, mist, detail)), gap(6))
		})
	}
	parts := []layout.FlexChild{
		about("Java", lang.T("Leave it empty for the one Mojang made for the version. That is nearly always the best.")),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return t.input(gtx, &u.java, nil, lang.T("Path to your own Java"))
				}), gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &u.browse, stone, &iconFolder, lang.T("Browse"))
				}))
		}),
		gap(16),
		about(lang.T("Java options"), lang.T("For people who know them, such as -XX:+UseZGC. Wrong ones stop the game.")),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.input(gtx, &u.options, nil, lang.T("No options")) }),
		gap(16),
		about(lang.T("Window"), lang.T("How the game opens. Versions before 1.6 decide it themselves.")),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			parts := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.window.layout(gtx, t, lang.T("Normal"), lang.T("Own size"), lang.T("Full screen"))
			})}
			if u.window.index == windowSized {
				number := func(e *widget.Editor, hint string) layout.FlexChild {
					return layout.Rigid(width(84, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return t.input(gtx, e, nil, hint)
					}))
				}
				parts = append(parts, gap(12), number(&u.width, lang.T("Width")), gap(8), layout.Rigid(t.text(body, regular, mist, "x")), gap(8), number(&u.height, lang.T("Height")))
			}
			return row(gtx, parts...)
		}),
	}
	if f.old != nil {
		parts = append(parts, gap(16),
			about(lang.T("Does it not start?"), lang.T("This compares the files of the game to their checksums and gets damaged ones again. Your worlds, mods and settings stay as they are.")),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = 0
				return t.button(gtx, &u.repair, stone, nil, lang.T("Repair game files"))
			}))
	}
	return t.list(gtx, &f.tuneList, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		return layout.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return column(gtx, parts...) })
	})
}

// pickJava lets the user look for a Java.
func (a *App) pickJava(done func(path string)) {
	if a.pick == nil || a.picking {
		return
	}
	a.picking = true
	a.async(func() func() {
		path, err := func() (string, error) {
			f, err := a.pick()
			if err != nil {
				return "", err
			}
			defer f.Close()
			file, ok := f.(*os.File) // as on all systems with a desktop
			if !ok {
				return "", errors.New(lang.T("the file cannot be opened"))
			}
			return launch.FindJava(file.Name())
		}()
		return func() {
			a.picking = false
			switch {
			case err == nil:
				done(path)
			case !errors.Is(err, explorer.ErrUserDecline):
				a.fail(sentence(err))
			}
		}
	})
}
