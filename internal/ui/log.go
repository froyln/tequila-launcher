package ui

import (
	"image"
	"io"
	"strings"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/io/clipboard"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/widget"
	"golang.org/x/image/font/gofont/gomono"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/launch"
)

// mono draws text whose letters all have the same width. It lives as long as
// the log is open, so that its font takes no memory otherwise.
type mono struct {
	face   []font.FontFace
	shaper *text.Shaper
	faces  int // how many the theme had, as it finds more when they are needed
}

func (m *mono) line(gtx layout.Context, t *theme, bad bool, s string) layout.Dimensions {
	t.need(s)
	if m.shaper == nil || m.faces != len(t.faces) {
		if m.face == nil {
			m.face, _ = opentype.ParseCollection(gomono.TTF) // without it, Barlow is used
			for i := range m.face {
				m.face[i].Font = font.Font{Typeface: "Mono"}
			}
		}
		m.faces = len(t.faces)
		m.shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(append(m.face[:len(m.face):len(m.face)], t.faces...)))
	}
	fg := mist
	if bad {
		fg = blush
	}
	return widget.Label{LineHeightScale: 1.3}.Layout(gtx, m.shaper, font.Font{Typeface: "Mono"}, small, s, brush(gtx, fg))
}

// wrong reports whether a line of a log tells of an error.
func wrong(s string) bool {
	return strings.Contains(s, "/ERROR]") || strings.Contains(s, "/FATAL]") || strings.Contains(s, "Exception")
}

// nextLine finds the next line of a log after one, starting over at the end. It
// looks for a text, or without one for errors, of which those that follow each
// other count as one. It is -1 if there is none.
func nextLine(lines []string, after int, find string) int {
	find = strings.ToLower(strings.TrimSpace(find))
	hit := func(i int) bool {
		if find != "" {
			return strings.Contains(strings.ToLower(lines[i]), find)
		}
		return wrong(lines[i]) && (i == 0 || !wrong(lines[i-1]))
	}
	for n := range lines {
		if i := (max(after, -1) + 1 + n) % len(lines); hit(i) {
			return i
		}
	}
	return -1
}

// cause is where to start reading after a crash: at the report of the game, or
// else at the first error.
func cause(lines []string) int {
	for i, s := range lines {
		if strings.Contains(s, "Minecraft Crash Report ----") {
			return i
		}
	}
	return nextLine(lines, -1, "")
}

// fix is what the button for a crash would do now, or nothing if there is
// nothing to do. note adds to the explanation why there is no button.
func (a *App) fix(id string, why launch.Crash, limit int) (name, note string, do func()) {
	it := a.library.instance(id)
	if it == nil {
		return "", "", nil
	}
	// change saves the instance, unless something else is being done with it.
	change := func(edit func(*core.Instance), done func() string) {
		it := a.library.instance(id)
		if it == nil || a.occupied(&it.Instance) {
			return
		}
		edit(&it.Instance)
		if err := a.dir.SaveInstance(it.Instance); err != nil {
			a.fail(lang.T("Could not save %s. %s", it.Name, err.Error()))
		} else {
			a.modal = nil
			a.say(done())
		}
		a.library.reload(a)
	}
	switch why.Fix {
	case launch.MoreMemory, launch.LessMemory:
		mb := launch.BetterMemory(why.Fix, it.MemoryMB, core.MinMemory, limit)
		if mb == it.MemoryMB {
			if why.Fix == launch.MoreMemory {
				note = lang.T("This instance already has all the memory that this computer allows.")
			}
			return "", note, nil
		}
		return lang.T("Give it %s", memory(mb)), "", func() {
			change(func(in *core.Instance) { in.MemoryMB = mb }, func() string { return lang.T("%s has %s of memory now.", it.Name, memory(mb)) })
		}
	case launch.LookAtMods:
		return lang.T("Show mods"), "", func() {
			if it := a.library.instance(id); it != nil {
				a.modal = nil
				a.openContents(it)
			}
		}
	case launch.MojangJava:
		if it.Java == "" {
			return "", "", nil
		}
		return lang.T("Use Mojang's Java"), "", func() {
			change(func(in *core.Instance) { in.Java = "" }, func() string { return lang.T("%s uses Mojang's Java now.", it.Name) })
		}
	case launch.RepairFiles:
		return lang.T("Repair game files"), "", func() {
			if it := a.library.instance(id); it != nil && a.repair(it) {
				a.modal = nil
			}
		}
	}
	return "", "", nil
}

// showLog opens what the game has written since it was started last. After a
// crash it says why, if that is known, and starts where the trouble does.
func (a *App) showLog(id, head string, crash bool) {
	r := a.runs[id]
	if r == nil || r.game == nil {
		return
	}
	var (
		list                            widget.List
		search                          widget.Editor
		next, copied, files, mend, done clickable
		help                            clickable // the fix for a crash
		font                            mono
		why                             launch.Crash
		limit                           int
	)
	search.SingleLine, search.Submit = true, true
	at := -1 // the line that was found, counted from the start of the game
	show := func(i, gone int) {
		if i >= 0 {
			at = gone + i
			list.ScrollTo(max(i-2, 0)) // with a little of what led to it
		}
	}
	if lines, count := r.game.Log(); crash {
		show(cause(lines), count-len(lines))
		it := a.library.instance(id)
		var known bool
		if why, known = launch.Diagnose(lines, it != nil && it.Java != ""); !known {
			why.Text = lang.T("The reason is not one that Tequila knows. The log below starts at the first error, if there is one.")
		}
		limit = core.MemoryLimit()
	}
	a.showModal(func(gtx layout.Context) layout.Dimensions {
		t := a.theme
		lines, count := r.game.Log()
		gone := count - len(lines)         // old lines are forgotten
		list.ScrollToEnd = len(lines) > 40 // a short log starts at the top
		further := next.Clicked(gtx)
		for {
			ev, ok := search.Update(gtx)
			if !ok {
				break
			}
			switch ev.(type) {
			case widget.ChangeEvent:
				at = -1
				if search.Len() > 0 {
					further = true
				}
			case widget.SubmitEvent:
				further = true
			}
		}
		if further {
			show(nextLine(lines, at-gone, search.Text()), gone)
		}
		if copied.Clicked(gtx) {
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(strings.Join(lines, "\n")))})
			a.say(lang.T("Log copied. Look through it before you post it, as it can hold your name."))
		}
		if files.Clicked(gtx) {
			a.open(a.dir.GameDir(id))
		}
		if done.Clicked(gtx) {
			a.modal = nil
		}
		if mend.Clicked(gtx) {
			if it := a.library.instance(id); it != nil && a.repair(it) {
				a.modal = nil
			}
		}
		var fixName, note string
		var fix func()
		if crash {
			fixName, note, fix = a.fix(id, why, limit)
			if fix != nil && help.Clicked(gtx) {
				fix()
			}
		}
		if !r.over {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(2 * pollEvery)})
		}
		button := func(c *clickable, main bool, ic *icon, name string) layout.FlexChild {
			face := stone
			if main {
				face = gold
			}
			return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, c, face, ic, name) })
		}
		card := func(gtx layout.Context) layout.Dimensions {
			if !crash {
				return layout.Dimensions{}
			}
			words := func(gtx layout.Context) layout.Dimensions {
				s := why.Text
				if note != "" {
					s += " " + note
				}
				return column(gtx,
					layout.Rigid(t.strong(17, white, lang.T("What happened"))), gap(4),
					layout.Rigid(t.lines(0, body, regular, mist, s)))
			}
			return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					sheet(gtx, pebble, image.Rectangle{Max: gtx.Constraints.Min})
					return layout.Dimensions{Size: gtx.Constraints.Min}
				}, pad(12, 14, func(gtx layout.Context) layout.Dimensions {
					if fix == nil {
						return words(gtx)
					}
					return beside(gtx, 360, words, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = 0
						return t.button(gtx, &help, gold, nil, fixName)
					})
				}))
			})
		}
		return width(1000, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(620))
			return column(gtx,
				layout.Rigid(t.strongs(text.Start, 2, heading, white, head)), gap(12),
				layout.Rigid(card),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					name := lang.T("Next error")
					if search.Len() > 0 {
						name = lang.T("Next match")
					}
					return row(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return t.input(gtx, &search, &iconSearch, lang.T("Search the log"))
						}), gap(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if nextLine(lines, -1, search.Text()) < 0 {
								gtx = gtx.Disabled()
							}
							return t.button(gtx, &next, stone, nil, name)
						}))
				}), gap(12),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints = layout.Exact(gtx.Constraints.Max)
					if len(lines) == 0 {
						return t.text(body, regular, mist, lang.T("Nothing yet."))(gtx)
					}
					return t.list(gtx, &list, len(lines), func(gtx layout.Context, i int) layout.Dimensions {
						return layout.Inset{Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								if gone+i == at {
									sheet(gtx, stone, image.Rectangle{Max: gtx.Constraints.Min})
								}
								return layout.Dimensions{Size: gtx.Constraints.Min}
							}, pad(1, 6, func(gtx layout.Context) layout.Dimensions { return font.line(gtx, t, wrong(lines[i]), lines[i]) }))
						})
					})
				}), gap(16),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = 0
					children := []layout.FlexChild{
						button(&copied, fix == nil, &iconCopy, lang.T("Copy")), gap(8),
						button(&files, false, &iconFolder, lang.T("Open folder")), gap(8),
					}
					if r.over && (fix == nil || why.Fix != launch.RepairFiles) {
						children = append(children, button(&mend, false, nil, lang.T("Repair game files")), gap(8))
					}
					return row(gtx, append(children, button(&done, false, nil, lang.T("Close")))...)
				}))
		})(gtx)
	})
}
