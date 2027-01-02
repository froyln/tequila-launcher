package ui

import (
	"context"
	"errors"
	"image"
	"os"
	"testing"

	"github.com/froyln/tequila-launcher/internal/update"
	"github.com/froyln/tequila-launcher/internal/web"
)

// tequila has a file for every system.
func tequila(version string) update.Release {
	return update.Release{Version: version, URL: "https://example.com/file", Sum: "0", Size: 100}
}

func TestNews(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	n := &a.news
	r, asked := update.Release{Version: web.Version}, 0
	n.latest = func(context.Context) (update.Release, error) { asked++; return r, nil }
	look := func() {
		a.toast = toast{}
		a.lookForNews()
		a.work.Wait()
		s.frame()
		a.work.Wait()
		s.frame()
	}
	shot := func(name string) {
		if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
			s.save(out, name)
		}
	}
	look()
	if n.release.Version != "" || a.toast.text != "" {
		t.Fatalf("this version is news: %q", a.toast.text)
	}

	// Without a file for this system there is only the page.
	r.Version = "99.10"
	look()
	if n.release.Version != "99.10" || a.toast.action != "Open page" {
		t.Fatalf("did not tell: %q", a.toast.action)
	}
	look()
	if kept, err := a.dir.LoadSettings(); a.toast.text != "" || err != nil || kept.Told != "99.10" {
		t.Errorf("told twice: %q, %v", a.toast.text, err)
	}
	s.click("Settings")
	s.click("Files")
	if !s.has("Open page") || s.has("Update by itself") {
		t.Error("Settings does not offer the page, or offers what cannot be done")
	}

	// The button of the message updates and starts again.
	n.possible, r = true, tequila("99.11")
	closed, installed := 0, 0
	a.quit = func() { closed++ }
	problem := errors.New("no space")
	n.install = func(ctx context.Context, got update.Release, add func(int64)) error {
		installed++
		add(got.Size)
		return problem
	}
	s.click("Instances")
	look()
	s.waitFor("the message to rest", func() bool { return a.toast.slide.at == 0 && a.enter.at == 0 })
	shot("news-message")
	s.click("Update")
	a.work.Wait()
	s.frame()
	if installed != 1 || !a.toast.bad || n.ready != "" || closed != 0 {
		t.Fatalf("a failure: %d installed, %q, %q", installed, a.toast.text, n.ready)
	}
	problem, a.toast = nil, toast{}
	s.click("Settings")
	s.click("Files")
	s.frame()
	shot("news")
	s.click("Update")
	a.work.Wait()
	s.frame()
	if n.ready != "99.11" || closed != 1 || !n.restart {
		t.Fatalf("ready %q, closed %d, restart %v", n.ready, closed, n.restart)
	}

	// A game goes before the restart.
	n.ready, n.restart = "", false
	a.runs = map[string]*run{"x": {cancel: func() {}}}
	a.update(true)
	a.work.Wait()
	s.frame()
	if n.ready != "99.11" || closed != 1 || a.toast.text == "" {
		t.Error("restarted during a game")
	}
	s.click("Restart now")
	if closed != 1 {
		t.Error("the button restarts during a game")
	}
	a.runs, a.toast = nil, toast{}
	s.frame()
	shot("news-ready")
	s.size = image.Pt(960, 620)
	shot("news-ready-small")
	s.click("Restart now")
	if closed != 2 {
		t.Error("the button does not restart")
	}

	// By itself it neither asks nor restarts, and closing does not wait for it.
	n.ready, n.restart, n.release = "", false, update.Release{}
	busy := make(chan bool)
	n.install = func(context.Context, update.Release, func(int64)) error { <-busy; return problem }
	s.frame()
	s.click("Update by itself")
	s.waitFor("the update", func() bool { return a.jobs[updateKey] != nil })
	if !a.mayClose() {
		t.Error("closing waits for an update that nobody asked for")
	}
	close(busy)
	a.work.Wait()
	s.frame()
	if n.ready != "99.11" || closed != 2 || a.toast.bad {
		t.Errorf("by itself: ready %q, closed %d, %q", n.ready, closed, a.toast.text)
	}

	// What fails by itself is only told as the news that it is.
	n.ready, n.release, problem, a.toast = "", update.Release{}, errors.New("no space"), toast{}
	r = tequila("99.12")
	look()
	if a.toast.bad || a.toast.action != "Update" {
		t.Errorf("a failure that nobody asked for: %q", a.toast.text)
	}

	a.toast = toast{}
	s.frame()
	s.click("Look for new versions")
	before := asked
	look()
	if asked != before || !a.settings.Quiet {
		t.Error("asked although it should not")
	}
}
