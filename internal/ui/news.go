package ui

import (
	"context"
	"errors"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/update"
	"github.com/froyln/tequila-launcher/internal/web"
)

// updateKey starts with a space, which no folder of an instance does.
const updateKey = " update"

// news is what is known about newer versions of the launcher.
type news struct {
	release  update.Release // newer than this one, if it has a version
	ready    string         // the version that the next start brings
	possible bool           // the launcher can replace itself
	restart  bool           // start again once the window is closed

	// Only the real window has these. Tests replace them.
	latest  func(context.Context) (update.Release, error)
	install func(context.Context, update.Release, func(int64)) error
}

// lookForNews finds out whether there is a newer version of the launcher, and
// installs it if the user wants that. Otherwise each is told about once, and
// Settings goes on showing it.
func (a *App) lookForNews() {
	n := &a.news
	if a.settings.Quiet || n.latest == nil || n.ready != "" || a.jobs[updateKey] != nil {
		return
	}
	a.async(func() func() {
		r, err := n.latest(context.Background())
		return func() {
			// Without an answer it is asked again at the next start.
			if err != nil || !content.IsRelease(r.Version) || content.CompareGames(r.Version, web.Version) <= 0 {
				return
			}
			n.release = r
			if a.settings.AutoUpdate && a.canUpdate() {
				a.update(false)
				return
			}
			a.tellNews()
		}
	})
}

// canUpdate reports whether the launcher can install the newer version itself.
func (a *App) canUpdate() bool { return a.news.possible && a.news.release.Fits() }

func (a *App) tellNews() {
	v := a.news.release.Version
	if a.settings.Told == v || a.toast.text != "" {
		return
	}
	a.settings.Told = v
	a.saveSettings()
	a.say(lang.T("Tequila %s is out.", v))
	if a.toast.action = lang.T("Open page"); a.canUpdate() {
		a.toast.action = lang.T("Update")
	}
	a.toast.do = a.getNews
}

// getNews is what the button about a newer version does.
func (a *App) getNews() {
	if a.canUpdate() {
		a.update(true)
	} else {
		a.open(update.Page)
	}
}

// update installs the newer version, or stops that if it is under way. If the
// user has asked for it, the launcher starts again, unless that would end
// something. Otherwise it stays in the background.
func (a *App) update(asked bool) {
	n := &a.news
	if j := a.jobs[updateKey]; j != nil {
		if j.silent { // now it is wanted
			j.silent = false
		} else {
			j.cancel()
		}
		return
	}
	if n.ready != "" {
		return
	}
	r := n.release
	ctx, j := a.begin(updateKey, "")
	j.silent = !asked
	j.Expect(r.Size)
	a.async(func() func() {
		defer j.cancel()
		err := n.install(ctx, r, j.Add)
		return func() {
			delete(a.jobs, updateKey)
			switch {
			case err == nil:
				n.ready = r.Version
				if !j.silent && !a.occupiedAtAll() {
					a.restart()
					return
				}
				a.say(lang.T("Tequila %s is ready. It is used the next time you open Tequila.", r.Version))
			case errors.Is(err, context.Canceled):
			case j.silent: // nobody has asked for it, and the button is still there
				a.tellNews()
			default:
				a.fail(lang.T("Tequila could not be updated. %s", sentence(err)))
			}
		}
	})
}

// occupiedAtAll reports whether closing the launcher would end something, or
// lose what the user is writing.
func (a *App) occupiedAtAll() bool {
	for _, r := range a.runs {
		if !r.over {
			return true
		}
	}
	return len(a.jobs) > 0 || a.unsaved()
}

// restart closes the launcher and opens it again.
func (a *App) restart() {
	if a.occupiedAtAll() {
		a.say(lang.T("Close your games and wait for what is being installed first."))
		return
	}
	a.news.restart = true
	a.quit()
}
