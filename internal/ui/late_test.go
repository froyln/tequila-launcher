package ui

import (
	"path/filepath"
	"testing"

	"gioui.org/layout"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/mojang"
)

func makeInstances(t *testing.T, s *screen, names ...string) (ids []string) {
	t.Helper()
	for _, n := range names {
		in, err := s.app.dir.CreateInstance(core.Instance{Name: n, GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 2048})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, in.ID)
	}
	s.app.library.reload(s.app)
	s.waitFor("the instances", func() bool { return len(s.app.library.items) == len(names) })
	return ids
}

// TestLateRead hands over what was read before a change after what was read
// later. It must not bring back what is gone.
func TestLateRead(t *testing.T) {
	s := newScreen(t, 1)
	a, c := s.app, &s.app.contents
	id := makeInstances(t, s, "Beans")[0]
	jar := filepath.Join(a.dir.GameDir(id), "mods", "old.jar")
	if err := core.WriteFile(jar, []byte("x")); err != nil {
		t.Fatal(err)
	}
	a.openContents(a.library.items[0])
	s.waitFor("the mods", func() bool { return len(c.items) == 1 })
	a.work.Wait()
	s.frame()

	c.reload(a)
	a.work.Wait()
	a.mu.Lock()
	late := a.queue
	a.queue = nil
	a.mu.Unlock()
	if err := a.dir.TrashFile(jar); err != nil {
		t.Fatal(err)
	}
	c.reload(a)
	a.work.Wait()
	s.frame()
	for _, f := range late {
		f()
	}
	if len(c.items) != 0 {
		t.Errorf("%v is back", c.items)
	}
}

// TestMenuOutlivesList removes an instance while a menu lists it.
func TestMenuOutlivesList(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.sites = []content.Source{fakeSite{}}
	ids := makeInstances(t, s, "Alpha", "Beta")
	s.click("Discover")
	s.frame()
	a.discover.filters = true
	s.frame()
	a.discover.fits.Click()
	s.frame()
	s.frame()
	if _, err := a.dir.DeleteInstance(ids[0]); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("one instance", func() bool { return len(a.library.items) == 1 })
	s.click("Beta")
	if a.discover.version != "1.21.1" {
		t.Errorf("fits %q", a.discover.version)
	}
}

// TestVersionsOffline keeps the versions from last time when there is no
// network.
func TestVersionsOffline(t *testing.T) {
	defer func(old string) { mojang.ManifestURL = old }(mojang.ManifestURL)
	mojang.ManifestURL = "http://127.0.0.1:1/"
	s := newScreen(t, 1)
	a := s.app
	a.sites = []content.Source{fakeSite{}}
	err := core.WriteJSON(filepath.Join(a.dir.Cache(), "versions.json"), map[string]any{"versions": []map[string]string{{"id": "1.21.1", "type": "release"}}})
	if err != nil {
		t.Fatal(err)
	}
	s.click("Discover")
	a.work.Wait()
	s.frame()
	if len(a.discover.games) != 1 {
		t.Errorf("knows %v", a.discover.games)
	}
}

// TestHiddenClicks looks for clicks only where there can be some.
func TestHiddenClicks(t *testing.T) {
	var c clickable
	c.Click()
	if c.Clicked(layout.Context{}) {
		t.Error("clicked before it was shown")
	}
	c.live = true
	if !c.Clicked(layout.Context{}) {
		t.Error("missed a click")
	}
	if c.Clicked(layout.Context{}); c.live {
		t.Error("goes on looking for something that is not shown")
	}
}
