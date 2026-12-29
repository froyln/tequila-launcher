package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/froyln/tequila-launcher/internal/core"
)

func TestShareMods(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	var files []string
	for range 3 {
		in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096})
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, filepath.Join(a.dir.GameDir(in.ID), "mods", "a.jar"))
		if err := core.WriteFile(files[len(files)-1], make([]byte, 2000000)); err != nil {
			t.Fatal(err)
		}
	}
	a.library.reload(a)
	s.waitFor("the instances", func() bool { return len(a.library.items) == 3 })
	s.click("Settings")
	s.click("Files")
	s.click("Share now")
	s.waitFor("the end", func() bool { return len(a.jobs) == 0 && a.toast.text != "" })
	if a.toast.bad || a.toast.text != "Freed 4.0 MB." {
		t.Errorf("says %q", a.toast.text)
	}
	s.waitFor("the sizes", func() bool { return a.prefs.sizes[2] == 4000000 })
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.save(out, "shared")
	}
	a.toast = toast{}
	s.click("Share now")
	s.waitFor("the end", func() bool { return len(a.jobs) == 0 && a.toast.text != "" })
	if !strings.HasPrefix(a.toast.text, "There is nothing") {
		t.Errorf("says %q", a.toast.text)
	}
	x, _ := os.Stat(files[0])
	y, _ := os.Stat(files[2])
	if !os.SameFile(x, y) {
		t.Error("nothing is shared")
	}
}
