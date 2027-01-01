package ui

import (
	"bytes"
	"compress/gzip"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/io/pointer"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/launch"
	"github.com/froyln/tequila-launcher/internal/mods"
)

func TestSaves(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.settings.Design = "worlds"
	add := func(name, version string) core.Instance {
		in, err := a.dir.CreateInstance(core.Instance{Name: name, GameVersion: version, Loader: core.Vanilla, MemoryMB: 4096, Scene: "frost", Seed: 7})
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	in, old := add("Beans", "1.21.1"), add("Old", "1.12.2")
	folder := func(id, name string) string { return filepath.Join(a.dir.GameDir(id), "saves", name) }
	world := func(name, title string) {
		var level, icon bytes.Buffer
		z := gzip.NewWriter(&level)
		z.Write([]byte("\x0a\x00\x07Version\x08\x00\x04Name\x00\x061.21.1\x00\x08\x00\x09LevelName\x00" + string(rune(len(title))) + title))
		z.Close()
		img := image.NewRGBA(image.Rect(0, 0, 64, 64))
		for i := range 64 * 64 {
			img.Set(i%64, i/64, color.RGBA{uint8(i % 64 * 4), 160, 90, 255})
		}
		if err := png.Encode(&icon, img); err != nil {
			t.Fatal(err)
		}
		for file, data := range map[string][]byte{"level.dat": level.Bytes(), "icon.png": icon.Bytes(), "region/r.mca": make([]byte, 2500000)} {
			if err := core.WriteFile(filepath.Join(folder(in.ID, name), file), data); err != nil {
				t.Fatal(err)
			}
		}
	}
	world("farm", "My farm")
	world("New World", "New World")
	a.library.reload(a)
	s.waitFor("the instances", func() bool { return len(a.library.items) == 2 })
	s.click("Beans")
	s.waitFor("the panel", func() bool { return s.has("Worlds") })
	s.click("Worlds")
	p := &a.saves
	s.waitFor("the worlds", func() bool { return a.page == pageSaves && len(p.worlds) == 2 && p.worlds[1].bytes > 0 })
	look := func(name string) {
		if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
			s.waitFor("pictures", func() bool { return a.worlds.loading == 0 && a.local.loading == 0 && a.enter.at == 0 })
			s.save(out, name)
		}
	}
	idle := func() bool { return len(a.jobs) == 0 && !a.toast.bad }

	s.click("Back up My farm")
	s.waitFor("the backup", func() bool { return idle() && len(p.backups) == 1 })
	a.toast = toast{}
	look("worlds")
	if os.Getenv("TEQUILA_SNAPSHOT") != "" {
		s.point("Copy New World", pointer.Move)
		time.Sleep(hintAfter)
		look("worlds-hint")
	}
	size := s.size
	s.size, a.settings.Design = image.Pt(960, 620), "minimal"
	look("worlds-minimal")
	s.size, a.settings.Design = size, "worlds"

	// Nothing happens while somebody plays.
	a.runs = map[string]*run{in.ID: {cancel: func() {}}}
	s.click("Back up My farm")
	if len(a.jobs) != 0 || a.toast.text == "" {
		t.Error("backs up a world that is in use")
	}
	a.runs, a.toast = nil, toast{}

	s.click("Backups (1)")
	look("worlds-backups")
	restore := "Restore My farm from " + when(p.backups[0].Saved, p.backups[0].Saved)
	s.click(restore)
	if a.modal == nil {
		t.Fatal("no question about the world that is there")
	}
	look("worlds-restore")
	s.click("Keep both")
	s.waitFor("both", func() bool { return idle() && len(p.worlds) == 3 })
	s.click(restore)
	s.click("Replace")
	s.waitFor("the end", idle)
	if list, _ := a.dir.ListTrash(); len(list) != 1 || !list[0].World() {
		t.Errorf("trash %+v", list)
	}

	// An older Minecraft needs a second question.
	p.copyTo(a, a.library.instance(in.ID), p.worlds[0])
	s.frame()
	s.click("Old")
	if a.modal == nil || !s.has("Add it anyway") {
		t.Fatal("no warning about the older Minecraft")
	}
	look("worlds-older")
	s.click("Cancel")
	if len(a.jobs) != 0 {
		t.Error("copied without a yes")
	}
	p.copyTo(a, a.library.instance(in.ID), p.worlds[0])
	s.frame()
	s.click("Old")
	s.click("Add it anyway")
	s.waitFor("the copy", func() bool { list, _ := mods.Worlds(a.dir, old.ID); return idle() && len(list) == 1 })

	s.click("Worlds (3)")
	s.click("Move New World to the trash")
	s.click("Move to trash")
	s.waitFor("the world to go", func() bool { return len(p.worlds) == 2 })

	a.pick = func(...string) (io.ReadCloser, error) { return nil, explorer.ErrUserDecline }
	s.click("Add a world")
	s.waitFor("the answer", func() bool { return !a.picking })
	if a.toast.bad {
		t.Error("choosing nothing is treated as a mistake")
	}
	file := p.backups[0].path
	a.pick = func(...string) (io.ReadCloser, error) { return os.Open(file) }
	s.click("Add a world")
	s.waitFor("the new world", func() bool { return idle() && len(p.worlds) == 3 })

	// In the trash they have their names.
	a.goTo(pageTrash)
	s.waitFor("the trash", func() bool { return len(a.trash.items) == 2 })
	if !s.has("Put back New World") || !s.has("Put back My farm") {
		t.Error("the trash does not name the worlds")
	}
	look("worlds-trash")
}

func TestOlder(t *testing.T) {
	for _, c := range []struct {
		instance, world string
		want            bool
	}{{"1.21.1", "1.21.1", false}, {"1.20.1", "1.21", true}, {"26.1", "1.21.1", false}, {"1.21.1", "26.1", true}, {"1.21.1", "", false}, {"24w14a", "1.20.1", false}, {"1.20.1", "24w14a", false}} {
		if got := older(&instanceItem{Instance: core.Instance{GameVersion: c.instance}}, c.world); got != c.want {
			t.Errorf("%s with a world of %s: %v", c.instance, c.world, got)
		}
	}
}

// All actions of the panel can be reached in the smallest window.
func TestLowPanel(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	if _, err := a.dir.CreateInstance(core.Instance{Name: "A long name that surely needs two whole lines", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096, Scene: "frost"}); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	it := a.library.items[0]
	a.library.selected = it.ID
	a.runs = map[string]*run{it.ID: {game: new(launch.Process), over: true}} // so that there is a log
	s.size = image.Pt(960, 620)
	s.waitFor("the panel", func() bool { return s.has("Log") && a.slide.at == 100 })
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
		s.save(out, "low-panel")
	}
	s.click("Move to trash")
	if a.modal == nil {
		t.Error("the last action is out of reach")
	}
}
