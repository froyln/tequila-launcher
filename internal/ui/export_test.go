package ui

import (
	"context"
	"errors"
	"image"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/mods"
)

func TestExport(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.settings.Design = "worlds"
	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.20.1", Loader: core.Forge, MemoryMB: 4096, Scene: "frost", Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"mods/a.jar", "config/a.toml", "saves/World/level.dat", "options.txt", "logs/latest.log", "shaderpacks/b.zip", "journeymap/map.png"} {
		if err := core.WriteFile(filepath.Join(a.dir.GameDir(in.ID), name), make([]byte, 300000)); err != nil {
			t.Fatal(err)
		}
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	it := a.library.items[0]

	// Not every loader has a name in modpacks.
	it.Loader = core.Ornithe
	a.openExport(it)
	if a.page == pageExport || a.modal == nil {
		t.Fatal("offers a modpack that cannot work")
	}
	s.click("Close")
	it.Loader = core.Forge
	a.runs = map[string]*run{in.ID: {cancel: func() {}}}
	a.openExport(it)
	if a.page == pageExport {
		t.Fatal("exports an instance that is in use")
	}
	a.runs, a.toast = nil, toast{}

	s.click("Beans")
	s.waitFor("the panel", func() bool { return s.has("Export modpack") })
	s.click("Export modpack")
	s.waitFor("the files", func() bool { return a.page == pageExport && a.exports.loaded })
	look := func(name string) {
		if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
			s.waitFor("pictures", func() bool { return a.worlds.loading == 0 && a.enter.at == 0 })
			s.save(out, name)
		}
	}
	look("export")
	size := s.size
	s.size, a.settings.Design = image.Pt(960, 620), "minimal"
	look("export-minimal")
	s.size, a.settings.Design = size, "worlds"
	s.click("Include saves")
	s.click("Include config")

	folder := t.TempDir()
	proposed := ""
	a.saveAs = func(name string) (io.WriteCloser, error) {
		proposed = name
		return nil, explorer.ErrUserDecline
	}
	s.click("Export modpack")
	s.waitFor("the answer", func() bool { return !a.picking })
	if a.toast.bad || len(a.jobs) != 0 || a.page != pageExport || proposed != "Beans 1.0.0.mrpack" {
		t.Fatalf("declined %q, says %q", proposed, a.toast.text)
	}

	a.saveAs = func(string) (io.WriteCloser, error) { return os.Create(filepath.Join(folder, "mine")) } // without an ending
	a.loaderVersions = func(context.Context, core.Loader, string) ([]string, string, error) {
		return nil, "1.20.1-47.2.0", nil
	}
	var got mods.Export
	proceed := make(chan error)
	a.makeExport = func(ctx context.Context, _ core.Dir, _ mods.Describer, e mods.Export, out *os.File, _ *mods.Job) ([]string, error) {
		got = e
		out.WriteString("pack")
		select {
		case err := <-proceed:
			return []string{"a.jar"}, err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	files := func() (names []string) {
		list, _ := os.ReadDir(folder)
		for _, f := range list {
			names = append(names, f.Name())
		}
		return names
	}
	again := func() {
		s.click("Export modpack")
		s.waitFor("the work", func() bool { return a.page == pageLibrary && len(a.jobs) == 1 })
	}
	again()
	if a.installing() == nil || a.installing().verb() != "Exporting" || !a.occupied(&it.Instance) {
		t.Error("nothing shows that it is being exported")
	}
	proceed <- nil
	s.waitFor("the end", func() bool { return len(a.jobs) == 0 && a.modal != nil })
	look("export-done")
	s.click("Close")
	if got.LoaderVersion != "47.2.0" || got.Name != "Beans" || got.Version != "1.0.0" || !slices.Equal(got.Parts, []string{"mods", "shaderpacks", "saves"}) {
		t.Errorf("exported %+v", got)
	}
	if !slices.Equal(files(), []string{"mine.mrpack"}) {
		t.Errorf("made %q", files())
	}

	// Nothing stays of what fails or is stopped.
	a.toast = toast{}
	s.click("Export modpack")
	s.waitFor("the files", func() bool { return a.page == pageExport && a.exports.loaded })
	again()
	proceed <- errors.New("no space left")
	s.waitFor("the end", func() bool { return len(a.jobs) == 0 })
	if !a.toast.bad || !strings.Contains(a.toast.text, "o space left") || len(files()) != 1 {
		t.Errorf("says %q, left %q", a.toast.text, files())
	}
	a.toast = toast{}
	s.click("Export modpack")
	s.waitFor("the files", func() bool { return a.page == pageExport && a.exports.loaded })
	again()
	a.stopPack(a.installing())
	s.click("Stop")
	s.waitFor("the end", func() bool { return len(a.jobs) == 0 })
	if a.toast.bad || len(files()) != 1 {
		t.Errorf("says %q, left %q", a.toast.text, files())
	}
}
