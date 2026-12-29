package ui

import (
	"context"
	"os"
	"testing"

	"github.com/froyln/tequila-launcher/internal/web"
)

func TestNews(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	version, asked := web.Version, 0
	a.latest = func(context.Context) string { asked++; return version }
	look := func() {
		a.toast = toast{}
		a.lookForNews()
		a.work.Wait()
		s.frame()
	}
	look()
	if a.news != "" || a.toast.text != "" {
		t.Fatalf("this version is news: %q", a.toast.text)
	}
	version = "99.10"
	look()
	if a.news != version || a.toast.text == "" {
		t.Fatal("did not tell")
	}
	look()
	if kept, err := a.dir.LoadSettings(); a.toast.text != "" || err != nil || kept.Told != version {
		t.Errorf("told twice: %q, %v", a.toast.text, err)
	}

	s.click("Settings")
	s.click("Files")
	if !s.has("Open page") {
		t.Error("Settings does not offer it")
	}
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.save(out, "news")
	}
	s.click("Look for new versions")
	before := asked
	look()
	if asked != before || !a.settings.Quiet {
		t.Error("asked although it should not")
	}
}
