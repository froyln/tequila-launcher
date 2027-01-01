package ui

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/io/key"

	"github.com/froyln/tequila-launcher/internal/core"
)

func TestTrash(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.settings.Design = "worlds"
	var last core.Instance
	for _, name := range []string{"Beans", "Create: Above and Beyond, my long winter world"} {
		in, err := a.dir.CreateInstance(core.Instance{Name: name, GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096, Scene: "frost", Seed: 7})
		if err != nil {
			t.Fatal(err)
		}
		last = in
	}
	mod := filepath.Join(a.dir.GameDir(last.ID), "mods", "sodium.jar")
	skin := filepath.Join(a.dir.Skins(), "blue-cat.png")
	for _, name := range []string{mod, skin} {
		if err := core.WriteFile(name, make([]byte, 1500000)); err != nil {
			t.Fatal(err)
		}
		if err := a.dir.TrashFile(name); err != nil {
			t.Fatal(err)
		}
	}
	old := filepath.Join(a.dir.Trash(), "x-20261228-101112.000001.png")
	if err := core.WriteFile(old, nil); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instances", func() bool { return len(a.library.items) == 2 })
	s.click("Beans")
	s.click("Move to trash")
	s.click("Move to trash")
	s.waitFor("the instance to go", func() bool { return len(a.library.items) == 1 })
	a.toast = toast{}

	s.click("Settings")
	s.click("Files")
	s.click("Open trash")
	p := &a.trash
	s.waitFor("the trash", func() bool { return len(p.items) == 4 })
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		look := func(name string) {
			s.waitFor("pictures", func() bool { return a.worlds.loading == 0 && a.local.loading == 0 })
			s.waitFor("the page to rest", func() bool { return a.enter.at == 0 })
			s.save(out, name)
		}
		look("trash")
		size := s.size
		s.size, a.settings.Design = image.Pt(960, 620), "minimal"
		look("trash-minimal")
		s.size, a.settings.Design = size, "worlds"
		s.click("Empty trash")
		look("trash-ask")
		s.click("Keep them")
	}

	s.click("Put back Beans")
	s.waitFor("the instance", func() bool { return len(a.library.items) == 2 && len(p.items) == 3 })
	// Not into an instance that is in use.
	a.runs = map[string]*run{last.ID: {cancel: func() {}}}
	s.click("Put back sodium.jar")
	if p.busy || a.toast.text == "" {
		t.Error("touches an instance that is in use")
	}
	delete(a.runs, last.ID)
	s.click("Put back sodium.jar")
	s.waitFor("the mod", func() bool { _, err := os.Stat(mod); return err == nil && len(p.items) == 2 })

	s.click("Delete blue cat for good")
	s.click("Keep it")
	if a.modal != nil || len(p.items) != 2 {
		t.Fatal("deleted without a yes")
	}
	s.click("Delete blue cat for good")
	s.click("Delete for good")
	s.waitFor("the skin to go", func() bool { return len(p.items) == 1 })
	if s.has("Put back x-20261228-101112.000001.png") {
		t.Error("offers to put back what has no place")
	}
	s.click("Empty trash")
	s.click("Delete everything")
	s.waitFor("the end", func() bool { return p.loaded && len(p.items) == 0 })
	if left, _ := os.ReadDir(a.dir.Trash()); len(left) != 0 || a.toast.bad {
		t.Errorf("left %v, %q", left, a.toast.text)
	}
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		a.toast = toast{}
		s.save(out, "trash-empty")
	}
	s.press(key.NameEscape)
	if a.page != pageSettings {
		t.Error("Escape does not go back to the settings")
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.Local)
	for hours, want := range map[int]string{1: "today", 10: "yesterday", 32: "yesterday", 34: "on 27 Feb 2026"} {
		if got := ago(now.Add(-time.Duration(hours)*time.Hour), now); got != want {
			t.Errorf("%d hours: got %q, want %q", hours, got, want)
		}
	}
}
