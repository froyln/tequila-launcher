package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// TestBlocked installs a mod that only its page offers.
func TestBlocked(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	lookEvery = 20 * time.Millisecond
	t.Cleanup(func() { lookEvery = 2 * time.Second })
	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	const sum = "f4d19d0b9e0eebbd1bec09ce0477820bf42d34dc"
	var local map[string]string
	a.getMods = func(_ context.Context, _ core.Dir, _ content.Source, _ core.Instance, _ []mods.Want, j *mods.Job) ([]mods.Item, error) {
		if local = j.Local; local[sum] == "" {
			return nil, &mods.WebOnly{Site: "Test", Files: []mods.Missing{{Title: "Shy Mod", Page: "https://example.org/shy", SHA1: sum, Size: 11}}}
		}
		return []mods.Item{{Title: "Shy Mod"}}, nil
	}
	install := func() { a.install(a.library.instance(in.ID), fakeSite{}, "key", nil, nil) }
	install()
	s.waitFor("the question", func() bool { return s.has("Page of Shy Mod") })
	s.click("Later")
	time.Sleep(3 * lookEvery)
	s.frame()

	// Another folder than the usual one.
	install()
	s.waitFor("the question", func() bool { return s.has("Page of Shy Mod") })
	dir := t.TempDir()
	at := filepath.Join(dir, "shy.jar")
	if err := os.WriteFile(at, []byte("shy content"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.pickDir = func() (string, error) { return dir, nil }
	s.click("Another folder")
	s.waitFor("the installation", func() bool { return a.modal == nil && len(a.jobs) == 0 && a.toast.text != "" })
	if local[sum] != at || a.toast.text != "Installed Shy Mod in Beans." || a.settings.Downloads != dir {
		t.Errorf("used %v and shows %q", local, a.toast.text)
	}
}
