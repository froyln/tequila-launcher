package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gioui.org/io/clipboard"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/auth"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/launch"
	"github.com/froyln/tequila-launcher/internal/mods"
)

const (
	pollEvery  = 250 * time.Millisecond // while a download is on screen
	signInTime = 10 * time.Minute
	// Minecraft's keys are good for a day. They are renewed well before that.
	sessionTime = 12 * time.Hour
)

// process is a game that has been started.
type process interface {
	Running() bool
	Wait() error
	Stop() error
	Kill() error
	Log() (lines []string, count int)
}

// startGame gets an instance ready and starts it. Tests replace it.
func startGame(ctx context.Context, d core.Dir, in core.Instance, who launch.Player, p *launch.Progress) (process, string, error) {
	g, err := launch.Prepare(ctx, d, in, p)
	if err != nil {
		return nil, "", err
	}
	r, err := g.Start(who)
	if err != nil {
		return nil, "", err
	}
	return r, g.LoaderVersion, nil
}

// run is one start of an instance, from the click until long after the game has
// closed, as its log can still be read.
type run struct {
	progress launch.Progress
	cancel   context.CancelFunc
	game     process   // nil while it is being prepared
	since    time.Time // when the game started
	over     bool
	stopping bool
}

// player is the accounts and the state of signing in.
type player struct {
	sessions map[string]cached // by UUID
	cancel   context.CancelFunc

	in   clickable
	rows map[string]*accountRow // in the settings, by UUID
	nav  clickable              // in the navigation
}

// cached is a session that is only kept in memory.
type cached struct {
	auth.Session
	at time.Time // when it was made
}

type accountRow struct{ use, out clickable }

// sessionFor is for the window goroutine. What it returns gets a session for
// the account that is active now, on another goroutine: the one in memory while
// it is young, otherwise a renewed one, and then renewing is called first. keep
// has to run on the window goroutine afterwards, and kept is as for renew.
func (a *App) sessionFor() func(ctx context.Context, renewing func()) (s auth.Session, keep func(), kept, err error) {
	id, have, renew := a.settings.AccountID, a.player.sessions[a.settings.AccountID], a.renew
	return func(ctx context.Context, renewing func()) (auth.Session, func(), error, error) {
		keep := func() {}
		if id != "" && have.UUID == id && time.Since(have.at) < sessionTime {
			return have.Session, keep, nil, nil
		}
		if renewing != nil {
			renewing()
		}
		s, kept, err := renew(ctx, id)
		if err == nil && s.UUID != id {
			err = auth.ErrExpired // never play as somebody else
		}
		if err != nil {
			return auth.Session{}, keep, nil, err
		}
		return s, func() { a.keepSession(s) }, kept, nil
	}
}

// keepSession remembers a session for as long as the launcher runs.
func (a *App) keepSession(s auth.Session) {
	if !a.settings.HasAccount(s.UUID) {
		a.forgetSecret(s.UUID) // signed out meanwhile, and renewing kept a new one
		return
	}
	if a.player.sessions == nil {
		a.player.sessions = map[string]cached{}
	}
	a.player.sessions[s.UUID] = cached{s, time.Now()}
	if a.settings.RenameAccount(s.Name, s.UUID) {
		a.saveSettings()
	}
}

// active returns the start of an instance that is not over, if there is one.
func (a *App) active(id string) *run {
	if r := a.runs[id]; r != nil && !r.over {
		return r
	}
	return nil
}

// status says what a start is doing, and how far it is from 0 to 1.
func (r *run) status() (text string, part float32) {
	switch {
	case r.stopping:
		return lang.T("Closing"), 1
	case r.game != nil:
		return lang.T("Running"), 1
	}
	step, done, total := r.progress.Now()
	if total <= 0 {
		return step, 0
	}
	part = min(float32(done)/float32(total), 1)
	return fmt.Sprintf("%s, %d%%", step, int(part*100)), part
}

// playAction is what the main button of an instance does at the moment.
func (l *library) playAction(a *App, it *instanceItem) action {
	r := a.active(it.ID)
	switch {
	case r == nil:
		return action{lang.T("Play"), "Enter", &iconPlay, func() { l.launch(a, it) }}
	case r.game == nil:
		return action{lang.T("Cancel"), "", &iconClose, func() { r.cancel() }}
	case r.stopping:
		return action{lang.T("End now"), "", &iconStop, func() { a.end(it.Name, r.game.Kill()) }}
	}
	return action{lang.T("Stop"), "", &iconStop, func() {
		a.ask(lang.T("Stop %s?", it.Name), lang.T("It closes right away. Leave the world in the game first, or the last minutes can be lost."),
			lang.T("Keep playing"), lang.T("Stop"), func() {
				if !r.over {
					r.stopping = true
					a.end(it.Name, r.game.Stop())
				}
			})
	}}
}

func (a *App) end(name string, err error) {
	if err != nil {
		a.fail(lang.T("Could not stop %s. %s", name, err.Error()))
	}
}

// playable reports whether anybody is signed in, or could be.
func (a *App) playable() bool { return a.settings.AccountID != "" || auth.ClientID != "" }

// launch starts an instance, after asking to sign in if nobody has.
func (l *library) launch(a *App, it *instanceItem) {
	if a.active(it.ID) != nil {
		return // the button shows what is going on
	}
	if a.settings.AccountID != "" {
		a.start(it)
		return
	}
	if !a.playable() {
		a.fail(lang.T("Signing in is not possible yet, and Minecraft needs it: Mojang has to approve Tequila first."))
		return
	}
	a.offer(lang.T("Sign in to play"), lang.T("Minecraft needs the Microsoft account that owns it."), lang.T("Not now"), nil, lang.T("Sign in"), func() { a.signIn(func() { a.start(it) }) })
}

// offer opens a question of which neither answer removes anything.
func (a *App) offer(head, detail, no string, other func(), yes string, do func()) {
	a.showModal(func(gtx layout.Context) layout.Dimensions {
		if a.no.Clicked(gtx) {
			a.modal = nil
			if other != nil {
				other()
			}
		}
		if a.yes.Clicked(gtx) {
			a.modal = nil
			do()
		}
		return a.dialog(gtx, head, detail, &a.no, no, &a.yes, gold, yes)
	})
}

// start prepares and runs an instance in the background.
func (a *App) start(it *instanceItem) {
	if a.occupied(&it.Instance) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{cancel: cancel}
	if a.runs == nil {
		a.runs = map[string]*run{}
	}
	a.runs[it.ID] = r
	in, session := it.Instance, a.sessionFor()
	account := auth.Account{Name: a.settings.Account, UUID: a.settings.AccountID}
	a.async(func() func() {
		defer cancel()
		r.progress.Begin(lang.T("Checking mods"), 0)
		// If the mods cannot be read, the game tells more about it.
		if list, _ := mods.Check(ctx, a.dir, in); len(list) > 0 && mods.ProblemsKey(list) != in.Accepted {
			canceled := ctx.Err() != nil // it always is after this function
			return func() {
				a.notStarted(it, r, context.Canceled)
				if !canceled {
					a.warn(it, list)
				}
			}
		}
		who := launch.Player{Name: account.Name, UUID: account.UUID}
		note := ""
		s, keep, kept, err := session(ctx, func() { r.progress.Begin(lang.T("Signing in"), 0) })
		switch {
		case err == nil:
			who.Name, who.Token = s.Name, s.Token
			if kept != nil {
				note = lang.T("You are signed in, but only until Tequila closes. %s", sentence(kept))
			}
		case auth.Down(err):
			// The account was checked when it signed in, so its own worlds stay open.
			note = lang.T("The sign-in services do not answer, so servers will not let you in.")
		default:
			return func() { a.notStarted(it, r, err) }
		}
		game, number, err := a.startGame(ctx, a.dir, in, who, &r.progress)
		return func() {
			keep()
			if err != nil {
				a.notStarted(it, r, err)
				return
			}
			if note != "" {
				a.say(note)
			}
			r.game, r.since = game, time.Now()
			a.started(in, number)
			a.follow(in, r)
		}
	})
}

// warn tells what is wrong with the mods of an instance before it starts. It
// asks again only when something else is wrong.
func (a *App) warn(it *instanceItem, list []mods.Problem) {
	const most = 4
	var lines []string
	for i, p := range list {
		if i == most && len(list) > most+1 {
			lines = append(lines, lang.T("And %s more.", strconv.Itoa(len(list)-most)))
			break
		}
		lines = append(lines, p.Text)
	}
	a.offer(lang.T("The mods of %s may not work together", it.Name), strings.Join(lines, "\n"), lang.T("Play anyway"), func() {
		it.Accepted = mods.ProblemsKey(list)
		if err := a.dir.SaveInstance(it.Instance); err != nil {
			a.fail(lang.T("Could not save %s. %s", it.Name, err.Error()))
		}
		a.library.reload(a)
		a.start(it)
	}, lang.T("Show mods"), func() { a.openContents(it) })
}

// follow waits for the end of a game.
func (a *App) follow(in core.Instance, r *run) {
	a.async(func() func() {
		err := r.game.Wait()
		return func() {
			r.over = true
			a.addTime(in.ID, time.Since(r.since))
			if err != nil {
				a.showLog(in.ID, lang.T("%s stopped because of an error", in.Name))
			}
		}
	})
}

// findGames looks for games that were started before the launcher was closed
// and opened again. What it returns belongs to the window goroutine.
func (a *App) findGames() func() {
	list, _ := a.dir.ListInstances() // the library tells what is wrong with others
	found := map[string]*run{}
	for _, in := range list {
		p, missed := launch.Running(a.dir, in.ID)
		if p != nil {
			found[in.ID] = &run{game: p, since: p.Since}
		}
		if n := int64(missed / time.Second); n > 0 {
			in.PlayedSeconds += n
			_ = a.dir.SaveInstance(in) // the library, which is read next, tells what is wrong
		}
	}
	return func() {
		for _, in := range list {
			if r := found[in.ID]; r != nil {
				if a.runs == nil {
					a.runs = map[string]*run{}
				}
				a.runs[in.ID] = r
				a.follow(in, r)
			}
		}
	}
}

// repair looks for damaged files in the background, and reports whether it can.
func (a *App) repair(it *instanceItem) bool {
	for _, r := range a.runs {
		if !r.over {
			a.say(lang.T("Close all games first, as they use the same files."))
			return false
		}
	}
	if a.occupied(&it.Instance) {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	r, last := &run{cancel: cancel}, a.runs[it.ID]
	if a.runs == nil {
		a.runs = map[string]*run{}
	}
	a.runs[it.ID] = r
	in := it.Instance
	a.async(func() func() {
		defer cancel()
		err := a.repairGame(ctx, a.dir, in, &r.progress)
		return func() {
			r.over = true
			delete(a.runs, in.ID)
			if last != nil { // its log can still be read
				a.runs[in.ID] = last
			}
			switch {
			case errors.Is(err, context.Canceled):
			case err != nil:
				a.fail(lang.T("Could not repair %s. %s", in.Name, sentence(err)))
			default:
				a.say(lang.T("The game files of %s are complete and undamaged.", in.Name))
			}
		}
	})
	return true
}

// renew gets a new session with the secret in the keychain. If only the new
// secret cannot be kept there, the session is still good, and kept says why.
func renew(ctx context.Context, uuid string) (s auth.Session, kept, err error) {
	if uuid == "" {
		return s, nil, auth.ErrExpired
	}
	secret, err := auth.Load(uuid)
	if errors.Is(err, auth.ErrNoKeychain) {
		return s, nil, err // it may only be locked, and signing in again would not help
	}
	if err != nil {
		return s, nil, auth.ErrExpired
	}
	if s, err = auth.Renew(ctx, secret); err != nil {
		return s, nil, err
	}
	return s, auth.Save(uuid, s.Refresh), nil
}

func (a *App) notStarted(it *instanceItem, r *run, err error) {
	r.over = true
	delete(a.runs, it.ID)
	switch {
	case errors.Is(err, context.Canceled):
	case errors.Is(err, auth.ErrExpired):
		a.offer(lang.T("Sign in again"), lang.T("Microsoft wants to know that it is still you."), lang.T("Not now"), nil, lang.T("Sign in"),
			func() { a.signIn(func() { a.start(it) }) })
	default:
		a.fail(lang.T("Could not start %s. %s", it.Name, sentence(err)))
	}
}

// started writes down what is only known once the game runs. The instance may
// have been edited since the click.
func (a *App) started(from core.Instance, number string) {
	for _, it := range a.library.items {
		if it.ID != from.ID {
			continue
		}
		it.Played = time.Now()
		if it.GameVersion == from.GameVersion && it.Loader == from.Loader {
			it.LoaderVersion = number
		}
		if err := a.dir.SaveInstance(it.Instance); err != nil {
			a.fail(lang.T("Could not save %s. %s", it.Name, err.Error()))
		}
		a.library.reload(a)
	}
}

// addTime counts how long an instance was played.
func (a *App) addTime(id string, played time.Duration) {
	it := a.library.instance(id)
	n := int64(played.Round(time.Second) / time.Second)
	if it == nil || n <= 0 { // the clock may have been changed
		return
	}
	it.PlayedSeconds += n
	if err := a.dir.SaveInstance(it.Instance); err != nil {
		a.fail(lang.T("Could not save %s. %s", it.Name, err.Error()))
	}
	a.library.reload(a) // the game has left worlds and screenshots, too
}

// playTime tells how long and when an instance was played, or nothing if it
// was not.
func playTime(in core.Instance, now time.Time) string {
	last := ""
	if !in.Played.IsZero() {
		last = ago(in.Played, now)
	}
	n := int(in.PlayedSeconds / 60)
	long := lang.T("%d h %d min", n/60, n%60)
	switch {
	case in.PlayedSeconds <= 0 && last == "":
		return ""
	case in.PlayedSeconds <= 0:
		return lang.T("Last played %s", last)
	case n < 1:
		long = lang.T("less than a minute")
	case n < 60:
		long = lang.Plural(n, "minute")
	case n%60 == 0 || n >= 10*60:
		long = lang.Plural(n/60, "hour")
	}
	if last != "" {
		last = lang.T(", last %s", last)
	}
	return lang.T("Played for %s%s", long, last)
}

// sentence makes an error look like the rest of a message.
func sentence(err error) string {
	s := err.Error()
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// signIn lets the user sign in in their browser, and then goes on.
func (a *App) signIn(then func()) {
	if a.player.cancel != nil {
		a.player.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), signInTime)
	a.player.cancel = cancel
	stop := new(clickable)
	a.showModal(func(gtx layout.Context) layout.Dimensions {
		if stop.Clicked(gtx) {
			cancel()
			a.modal = nil
		}
		t := a.theme
		return width(420, func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Rigid(t.strong(heading, white, lang.T("Go on in your browser"))), gap(8),
				layout.Rigid(t.lines(0, body, regular, mist, lang.T("Microsoft's page has opened there. This closes by itself when you are done."))), gap(20),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return t.button(gtx, stop, stone, nil, lang.T("Cancel")) })
				}))
		})(gtx)
	})
	a.async(func() func() {
		s, err := auth.SignIn(ctx, func(page string) {
			a.async(func() func() { return func() { a.open(page) } })
		})
		var kept error
		if err == nil {
			kept = auth.Save(s.UUID, s.Refresh)
		}
		return func() {
			stopped := ctx.Err() == context.Canceled
			cancel()
			if stopped && err != nil {
				return // Cancel, or another try
			}
			a.modal = nil
			if errors.Is(err, context.Canceled) {
				return
			}
			if errors.Is(err, context.DeadlineExceeded) {
				err = errors.New(lang.T("nobody signed in for ten minutes"))
			}
			if err != nil {
				a.fail(lang.T("Could not sign in. %s", sentence(err)))
				return
			}
			a.settings.AddAccount(s.Name, s.UUID)
			a.saveSettings()
			a.keepSession(s)
			if kept != nil {
				a.fail(lang.T("You are signed in, but only until Tequila closes. %s", sentence(kept)))
			}
			then()
		}
	})
}

// useAccount makes one of the signed-in players the active one.
func (a *App) useAccount(id string) {
	for _, who := range a.settings.Accounts {
		if who.ID == id {
			a.settings.Account, a.settings.AccountID = who.Name, who.ID
			a.saveSettings()
		}
	}
}

func (a *App) signOut(id string) {
	a.settings.RemoveAccount(id)
	delete(a.player.sessions, id)
	a.saveSettings()
	a.forgetSecret(id)
}

func (a *App) forgetSecret(id string) {
	forget := a.forget
	a.async(func() func() {
		_ = forget(id) // without a keychain there is nothing to forget
		return nil
	})
}

// playButton is the main button in the panel, with what is going on above it.
func (l *library) playButton(gtx layout.Context, a *App, it *instanceItem, do action) layout.Dimensions {
	t, r := a.theme, a.active(it.ID)
	if r == nil {
		face, fg, note := gold, umber, ""
		switch {
		case !a.playable():
			face, fg, note = stone, white, lang.T("Nobody can sign in yet, as Mojang has to approve Tequila first.")
		case a.settings.AccountID == "":
			note = lang.T("Asks you to sign in first.")
		}
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return l.panel[0].block(gtx, lang.T("Play %s", it.Name), face, 7, 16, func(gtx layout.Context) layout.Dimensions {
					return row(gtx, layout.Rigid(iconPlay.layout(22, fg)), gap(4), layout.Rigid(t.strong(16, fg, lang.T("Play"))))
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if note == "" {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 6}.Layout(gtx, t.lines(0, small, regular, mist, note))
			}))
	}
	text, part := r.status()
	return column(gtx,
		layout.Rigid(t.strong(small, gold, text)), gap(6),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if r.game != nil {
				return layout.Dimensions{}
			}
			size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(6))
			bar(gtx, size, part)
			return layout.Dimensions{Size: size}
		}), gap(10),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return l.panel[0].block(gtx, do.name+" "+it.Name, stone, 7, 16, func(gtx layout.Context) layout.Dimensions {
				return row(gtx, layout.Rigid(do.icon.layout(18, white)), gap(6), layout.Rigid(t.strong(16, white, do.name)))
			})
		}))
}

// bar shows how much of something is done.
func bar(gtx layout.Context, size image.Point, part float32) {
	sheet(gtx, pebble, image.Rectangle{Max: size})
	if w := int(float32(size.X) * part); w > 0 {
		sheet(gtx, gold, image.Rect(0, 0, max(w, size.Y), size.Y))
	}
}

// showLog opens what the game has written since it was started last.
func (a *App) showLog(id, head string) {
	r := a.runs[id]
	if r == nil || r.game == nil {
		return
	}
	list := &widget.List{}
	var copied, files, mend, done clickable
	a.showModal(func(gtx layout.Context) layout.Dimensions {
		t := a.theme
		lines, _ := r.game.Log()
		list.ScrollToEnd = len(lines) > 40 // a short log starts at the top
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
		if !r.over {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(2 * pollEvery)})
		}
		return width(820, func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Rigid(t.strongs(0, 2, heading, white, head)), gap(12),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.Y = min(gtx.Dp(420), gtx.Constraints.Max.Y-gtx.Dp(60))
					gtx.Constraints.Min = gtx.Constraints.Max
					if len(lines) == 0 {
						return t.text(body, regular, mist, lang.T("Nothing yet."))(gtx)
					}
					return t.list(gtx, list, len(lines), func(gtx layout.Context, i int) layout.Dimensions {
						fg := mist
						if s := lines[i]; strings.Contains(s, "/ERROR]") || strings.Contains(s, "/FATAL]") || strings.Contains(s, "Exception") {
							fg = blush
						}
						return layout.Inset{Right: 14, Bottom: 2}.Layout(gtx, t.lines(0, small, regular, fg, lines[i]))
					})
				}), gap(16),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = 0
					return row(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, &done, gold, nil, lang.T("Close")) }), gap(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.button(gtx, &copied, stone, &iconCopy, lang.T("Copy"))
						}), gap(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return t.button(gtx, &files, stone, &iconFolder, lang.T("Open folder"))
						}), gap(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !r.over {
								return layout.Dimensions{}
							}
							return t.button(gtx, &mend, stone, nil, lang.T("Repair game files"))
						}))
				}))
		})(gtx)
	})
}
