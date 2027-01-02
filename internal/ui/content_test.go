package ui

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/mods"
	"github.com/froyln/tequila-launcher/internal/mojang"
)

// fakeSite has two mods, with two versions each.
type fakeSite struct{}

var fakeMods = []content.Project{
	{ID: "sodium", Title: "Sodium", Description: "The fastest and most compatible rendering optimization mod for Minecraft", Author: "jellysquid3", Page: "https://example.org/sodium", Color: 0x4fae58, Downloads: 90e6},
	{ID: "iris", Title: "Iris Shaders", Description: "A modern shader pack loader that works with Sodium", Author: "coderbot", Page: "https://example.org/iris", Color: 0x8a5cc8, Downloads: 70e6},
}

func (fakeSite) Name() string          { return "Test" }
func (fakeSite) Kinds() []content.Kind { return mods.Kinds }
func (fakeSite) Filters() bool         { return true }
func (fakeSite) Categories(context.Context, content.Kind) ([]content.Category, error) {
	return nil, nil
}
func (fakeSite) Search(context.Context, content.Query) (content.Result, error) {
	return content.Result{Hits: fakeMods, Total: 2}, nil
}
func (fakeSite) Project(_ context.Context, id string) (content.Project, error) {
	return content.Project{ID: id}, nil
}
func (fakeSite) Versions(_ context.Context, id, _, _ string) ([]content.Version, error) {
	v := func(n string, day int) content.Version {
		return content.Version{ID: id + n, Name: id + " " + n, Channel: "release", Published: time.Date(2026, 3, day, 12, 0, 0, 0, time.UTC),
			GameVersions: []string{"1.21.1"}, Loaders: []string{"fabric"}, File: content.File{Name: id + n + ".jar", Size: 1.6e6}}
	}
	return []content.Version{v("2", 9), v("1", 2)}, nil
}

// TestMods installs from Discover and looks after what is installed.
func TestMods(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.sites = []content.Source{fakeSite{}}
	proceed := make(chan struct{}, 9)
	a.getMods = func(_ context.Context, d core.Dir, _ content.Source, in core.Instance, wants []mods.Want, _ *mods.Job) ([]mods.Item, error) {
		<-proceed
		list, err := mods.List(d, in.ID)
		if err != nil {
			return nil, err
		}
		w := wants[0]
		if w.Version == nil {
			w.Version = &content.Version{ID: w.Project.ID + "2", Name: w.Project.ID + " 2", Published: time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC)}
		}
		for i, old := range list {
			if old.Project == w.Project.ID {
				list = append(list[:i], list[i+1:]...)
				break
			}
		}
		it := mods.Item{Kind: w.Kind, File: w.Project.ID + ".jar", Site: "Test", Project: w.Project.ID, Title: w.Project.Title, Color: w.Project.Color,
			Page: w.Project.Page, Version: w.Version.ID, VersionName: w.Version.Name, Published: w.Version.Published}
		if it.Project == "iris" {
			it.Needs = []string{"sodium"}
		}
		folder := filepath.Join(d.GameDir(in.ID), "mods")
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(folder, it.File), []byte("x"), 0o644); err != nil {
			return nil, err
		}
		return []mods.Item{it}, core.WriteJSON(d.ContentFile(in.ID), append(list, it))
	}
	out := os.Getenv("TEQUILA_SNAPSHOT")
	picture := func(name string) {
		if out != "" {
			s.waitFor("pictures", func() bool { return a.worlds.loading == 0 && a.toast.slide.at == 0 })
			s.save(out, name)
		}
	}
	for _, in := range []core.Instance{{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric}, {Name: "Plain", GameVersion: "1.21.1", Loader: core.Vanilla}} {
		in.MemoryMB = 4096
		if _, err := a.dir.CreateInstance(in); err != nil {
			t.Fatal(err)
		}
	}
	a.library.reload(a)
	s.waitFor("the instances", func() bool { return len(a.library.items) == 2 })

	// Without an instance in mind, it asks. The one without a loader is no choice.
	s.click("Discover")
	s.waitFor("results", func() bool { return len(a.discover.hits) == 2 })
	s.click("Sodium")
	s.waitFor("versions", func() bool { return len(a.discover.versions) == 2 })
	s.click("Install sodium 1")
	if a.modal == nil || s.has("Plain") {
		t.Fatal("nobody was asked which instance, or one was offered that cannot use mods")
	}
	s.click("Beans")
	if !s.has("Cancel, 0%") {
		t.Fatal("nothing shows that it is being installed")
	}
	picture("mods-installing")
	a.start(a.library.instance(a.discover.target))
	if len(a.runs) > 0 {
		t.Fatal("the game started while a mod was being installed")
	}
	a.toast = toast{}
	proceed <- struct{}{}
	s.waitFor("the installation", func() bool { return len(a.jobs) == 0 })
	if a.toast.text != "Installed Sodium in Beans." {
		t.Fatalf("shows %q", a.toast.text)
	}

	// From the page of the instance it is clear where things go.
	s.click("Instances")
	s.click("Beans")
	s.press("M", key.ModShortcut)
	s.waitFor("the list", func() bool { return s.has("Use Sodium") })
	s.click("Add mods")
	s.waitFor("results", func() bool { return len(a.discover.hits) == 2 && a.discover.have != nil })
	s.click("Iris Shaders")
	s.click("Install")
	if a.modal != nil {
		t.Fatal("asked for the instance again")
	}
	proceed <- struct{}{}
	s.waitFor("the installation", func() bool { return len(a.jobs) == 0 && s.has("Installed") })
	a.toast = toast{}
	picture("mods-discover")

	s.click("Instances")
	s.press("M", key.ModShortcut)
	s.waitFor("the list", func() bool { return s.has("Use Iris Shaders") })
	s.click("Look for updates")
	s.waitFor("updates", func() bool { return s.has("Update all (1)") })
	picture("mods-list")
	s.app.toast = toast{}
	s.click("Update")
	proceed <- struct{}{}
	s.waitFor("the update", func() bool { return len(a.jobs) == 0 && !s.has("Update") })

	// Iris needs Sodium.
	s.click("Use Sodium")
	if a.modal == nil {
		t.Fatal("no warning")
	}
	s.click("Turn off")
	file := filepath.Join(a.dir.GameDir(a.contents.id), "mods", "sodium.jar")
	s.waitFor("the file to change", func() bool { _, err := os.Stat(file + ".disabled"); return err == nil })
	s.waitFor("the list", func() bool { return len(a.contents.items) == 2 && a.contents.items[1].Off })
	s.click("Use Sodium")
	s.waitFor("the file to change back", func() bool { _, err := os.Stat(file); return err == nil })
	s.waitFor("the list", func() bool { return !a.contents.items[1].Off })
	s.click("Remove Iris Shaders")
	s.click("Move to trash")
	s.waitFor("the list to shrink", func() bool { return len(a.contents.items) == 1 })
	if a.toast.bad {
		t.Fatal(a.toast.text)
	}

	// Files of a game that runs are left alone.
	a.toast = toast{}
	a.start(a.library.instance(a.contents.id))
	s.click("Use Sodium")
	if !strings.Contains(a.toast.text, "in use") {
		t.Errorf("shows %q", a.toast.text)
	}
	s.press(key.NameEscape)
	if a.page != pageLibrary {
		t.Error("Escape does not lead back")
	}
	a.library.selected = a.library.items[1].ID
	s.press("M", key.ModShortcut)
	s.frame()
	a.settings.Design = "minimal"
	picture("mods-plain")
}

// hashSite knows every file as the first version of Sodium.
type hashSite struct{ fakeSite }

func (hashSite) Newest(context.Context, []string, string, []string) (map[string]content.Found, error) {
	return nil, nil
}
func (s hashSite) Lookup(ctx context.Context, hashes []string) (map[string]content.Found, error) {
	versions, err := s.Versions(ctx, "sodium", "", "")
	found := map[string]content.Found{}
	for _, h := range hashes {
		found[h] = content.Found{Kind: content.Mod, Project: fakeMods[0], Version: versions[1]}
	}
	return found, err
}

// TestAddedByHand looks for updates of a mod that Tequila did not install.
func TestAddedByHand(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.sites = []content.Source{hashSite{}}
	id := makeInstances(t, s, "Beans")[0]
	if err := core.WriteFile(filepath.Join(a.dir.GameDir(id), "mods", "mine.jar"), []byte("x")); err != nil {
		t.Fatal(err)
	}
	a.openContents(a.library.items[0])
	s.waitFor("the list", func() bool { return s.has("Use mine.jar") })
	s.click("Look for updates")
	s.waitFor("its name and update", func() bool { return s.has("Use Sodium") && s.has("Update all (1)") && s.has("Update") })
}

type packSite struct{ fakeSite }

func (packSite) Kinds() []content.Kind { return []content.Kind{content.Modpack} }

// TestPacks turns a modpack into an instance.
func TestPacks(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.sites = []content.Source{packSite{}}
	lookEvery = 20 * time.Millisecond
	t.Cleanup(func() { lookEvery = 2 * time.Second })
	proceed := make(chan struct{})
	a.getPack = func(ctx context.Context, d core.Dir, _ content.Source, p content.Project, v content.Version, mb int, _ *mods.Job) (core.Instance, []mods.Missing, error) {
		select {
		case <-proceed:
		case <-ctx.Done():
			return core.Instance{}, nil, ctx.Err()
		}
		if v.ID != p.ID+"2" {
			t.Errorf("installs %s", v.ID)
		}
		in, err := d.CreateInstance(core.Instance{Name: p.Title, GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: mb})
		if err != nil {
			return in, nil, err
		}
		missing := []mods.Missing{{Title: "Shy Mod", Path: "mods/shy.jar", Page: "https://example.org/shy", SHA1: "f4d19d0b9e0eebbd1bec09ce0477820bf42d34dc", Size: 11}, {Title: "Lost Mod", Page: "https://example.org/lost"}}
		file := filepath.Join(d.GameDir(in.ID), "mods", "own.jar")
		return in, missing, errors.Join(os.WriteFile(file, nil, 0o644),
			core.WriteJSON(d.ContentFile(in.ID), []mods.Item{{Kind: content.Mod, File: "own.jar", Pack: true}}),
			core.WriteJSON(d.PackFile(in.ID), map[string]any{"site": "Test", "project": p.ID, "title": p.Title, "version": p.ID + "1", "versionName": "sodium 1", "missing": missing}))
	}
	out := os.Getenv("TEQUILA_SNAPSHOT")
	picture := func(name string) {
		if out != "" {
			s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
			s.save(out, name)
		}
	}
	s.click("Discover")
	s.waitFor("results", func() bool { return len(a.discover.hits) == 2 })
	s.click("Sodium")
	s.waitFor("versions", func() bool { return len(a.discover.versions) == 2 })

	// It can be stopped, after a question.
	s.click("Install")
	if !s.has("Cancel, 0%") {
		t.Fatal("nothing shows that it is being installed")
	}
	picture("packs-installing")
	s.click("Cancel, 0%")
	s.click("Stop")
	s.waitFor("the end", func() bool { return len(a.jobs) == 0 })
	if a.toast.text != "" || len(a.library.items) > 0 {
		t.Fatalf("after stopping it shows %q and %d instances", a.toast.text, len(a.library.items))
	}

	// It goes on while the user looks at something else.
	s.click("Install")
	s.click("Instances")
	if !s.has("Installing, 0%") {
		t.Error("the main page does not show it")
	}
	picture("packs-library")
	proceed <- struct{}{}
	s.waitFor("the instance", func() bool { return len(a.jobs) == 0 && len(a.library.items) == 1 })
	if a.modal == nil || !s.has("Open pages") {
		t.Fatal("nobody is told about the missing file")
	}
	picture("packs-missing")
	s.click("Later")
	if a.library.current() == nil {
		t.Error("the new instance is not selected")
	}
	s.press("M", key.ModShortcut)
	s.waitFor("the list", func() bool { return s.has("Use own.jar") && s.has("1 file missing") })
	// The dialog takes the file as soon as it is there.
	s.click("1 file missing")
	s.waitFor("a look", func() bool { return !a.awaited.last.IsZero() })
	picture("packs-one-missing")
	if err := os.WriteFile(filepath.Join(a.settings.Downloads, "shy(1).jar"), []byte("shy content"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.waitFor("the file", func() bool { return a.modal == nil && s.has("Use Shy Mod") && !s.has("1 file missing") })
	if a.toast.bad || !strings.Contains(a.toast.text, "has all its files") {
		t.Errorf("shows %q", a.toast.text)
	}
	a.toast = toast{}
	if s.has("Look for updates") {
		t.Error("offers to update what belongs to the modpack")
	}
	s.waitFor("the versions", func() bool { return s.has("sodium 2 is out") })
	picture("packs-list")

	// An update asks first, can be stopped, and nothing else happens meanwhile.
	report := mods.Report{Beside: []string{"config/a.txt"}}
	a.movePack = func(ctx context.Context, d core.Dir, _ content.Source, id string, v content.Version, _ *mods.Job) (mods.Report, error) {
		select {
		case <-proceed:
		case <-ctx.Done():
			return mods.Report{}, ctx.Err()
		}
		return report, core.WriteJSON(d.PackFile(id), map[string]any{"site": "Test", "project": "sodium", "title": "Sodium", "version": v.ID, "versionName": v.Name})
	}
	s.click("Update modpack")
	s.click("Change")
	s.waitFor("the start", func() bool { return s.has("Cancel, 0%") })
	it := a.library.instance(a.contents.id)
	a.start(it)
	openForm(a, &it.Instance)
	a.library.remove(a, it)
	if len(a.runs) > 0 || a.page != pageContents || !strings.Contains(a.toast.text, "still working on") {
		t.Error("the instance could be used during its update")
	}
	a.toast = toast{}
	picture("packs-updating")
	s.click("Cancel, 0%")
	s.click("Stop")
	s.waitFor("the end", func() bool { return len(a.jobs) == 0 })
	s.click("Update modpack")
	s.click("Change")
	proceed <- struct{}{}
	s.waitFor("the report", func() bool { return a.modal != nil && s.has("Open folder") && len(a.jobs) == 0 })
	picture("packs-report")
	s.click("Done")
	s.waitFor("the new version", func() bool { return s.has("Up to date") && s.has("Sodium, sodium 2") })

	// Any other version can be chosen as well.
	report = mods.Report{}
	s.click("Other versions")
	s.click("sodium 1")
	s.click("Change")
	proceed <- struct{}{}
	s.waitFor("the old version", func() bool { return a.toast.text == "Sodium now has sodium 1." })
}

func TestDataPacks(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.sites = []content.Source{fakeSite{}}
	var got []mods.Want
	a.getMods = func(_ context.Context, d core.Dir, _ content.Source, in core.Instance, wants []mods.Want, _ *mods.Job) ([]mods.Item, error) {
		got = wants
		w := wants[0]
		it := mods.Item{Kind: w.Kind, World: w.World, WorldName: w.World, File: w.Project.ID + ".zip", Site: "Test", Project: w.Project.ID, Title: w.Project.Title, Color: w.Project.Color, Version: "1", VersionName: "sodium 1"}
		file := filepath.Join(d.GameDir(in.ID), "saves", w.World, "datapacks", it.File)
		have, err := mods.List(d, in.ID)
		return []mods.Item{it}, errors.Join(err, core.WriteFile(file, []byte("x")), core.WriteJSON(d.ContentFile(in.ID), append(have, it)))
	}
	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Vanilla, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	world := func(name string) {
		if err := core.WriteFile(filepath.Join(a.dir.GameDir(in.ID), "saves", name, "level.dat"), nil); err != nil {
			t.Fatal(err)
		}
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	a.openContents(a.library.items[0])
	s.waitFor("the page", func() bool { return a.contents.loaded })
	s.click("Data packs")
	s.click("Add data packs")
	s.waitFor("results", func() bool { return len(a.discover.hits) == 2 })
	s.click("Sodium")
	s.waitFor("versions", func() bool { return len(a.discover.versions) == 2 })
	s.click("Install")
	s.waitFor("the advice", func() bool { return strings.Contains(a.toast.text, "no worlds yet") })

	world("Farm") // the only one, so there is nothing to ask
	s.click("Install")
	s.waitFor("the installation", func() bool { return a.toast.text == "Installed Sodium in Farm." })
	world("Castle")
	s.click("Install") // it is in one world, and can go into the other as well
	s.waitFor("the question", func() bool { return a.modal != nil })
	s.click("Castle")
	s.waitFor("the installation", func() bool { return a.toast.text == "Installed Sodium in Castle." })
	if len(got) != 1 || got[0].Kind != content.DataPack || got[0].World != "Castle" {
		t.Errorf("asked for %+v", got)
	}

	a.toast = toast{}
	a.openContents(a.library.items[0])
	s.waitFor("the page", func() bool { return a.contents.loaded })
	s.click("Data packs (2)")
	s.waitFor("the list", func() bool { return s.has("sodium 1, in Farm") && s.has("sodium 1, in Castle") })
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
		s.save(out, "datapacks")
	}
}

func TestPackFile(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	file := filepath.Join(t.TempDir(), "pack.zip")
	choose := func(name, body string) {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		w, _ := z.Create(name)
		w.Write([]byte(body))
		if err := errors.Join(z.Close(), os.WriteFile(file, b.Bytes(), 0o644)); err != nil {
			t.Fatal(err)
		}
		a.toast = toast{}
		openForm(a, nil)
		s.frame()
		s.click("Import")
		s.click("A modpack file")
	}
	a.pick = func(...string) (io.ReadCloser, error) { return os.Open(file) }
	proceed := make(chan struct{})
	a.getPackFile = func(ctx context.Context, d core.Dir, _ []content.Source, p mods.PackFile, mb int, _ *mods.Job) (core.Instance, []mods.Missing, error) {
		<-proceed
		in, err := d.CreateInstance(core.Instance{Name: p.Title, GameVersion: p.Pack.GameVersion, Loader: core.Fabric, MemoryMB: mb})
		return in, nil, err
	}

	choose("readme.txt", "x")
	s.waitFor("an explanation", func() bool { return a.toast.bad })
	choose("manifest.json", `{"name":"Hers","minecraft":{"version":"1.20.1"}}`)
	s.waitFor("the need for a key", func() bool { return a.modal != nil && s.has("Open Settings") })
	s.click("Not now")

	choose("modrinth.index.json", `{"formatVersion":1,"game":"minecraft","name":"Bob's pack","dependencies":{"minecraft":"1.21.1","fabric-loader":"0.18.5"}}`)
	s.waitFor("the question", func() bool { return a.modal != nil && s.has("Install") })
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
		s.save(out, "packfile-ask")
	}
	s.click("Not now")
	if len(a.jobs) > 0 {
		t.Fatal("installed without a yes")
	}
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.save(out, "packfile-form")
	}
	s.click("Import")
	s.click("A modpack file")
	s.waitFor("the question", func() bool { return a.modal != nil && s.has("Install") })
	s.click("Install")
	if a.page != pageLibrary || len(a.jobs) != 1 {
		t.Fatal("nothing shows that it is being installed")
	}
	proceed <- struct{}{}
	s.waitFor("the instance", func() bool {
		return len(a.jobs) == 0 && len(a.library.items) == 1 && a.library.items[0].Name == "Bob's pack"
	})

	a.pick = func(...string) (io.ReadCloser, error) { return nil, explorer.ErrUserDecline }
	a.toast = toast{}
	openForm(a, nil)
	s.frame()
	s.click("Import")
	s.click("A modpack file")
	s.waitFor("the end", func() bool { return !a.picking })
	if a.toast.bad || a.modal != nil {
		t.Error("choosing nothing is treated as a mistake")
	}
}

func TestImport(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	prism := filepath.Join(t.TempDir(), "PrismLauncher")
	add := func(id, name, part string) {
		dir := filepath.Join(prism, "instances", id)
		if err := errors.Join(core.WriteFile(filepath.Join(dir, "instance.cfg"), []byte("name="+name+"\nlastLaunchTime=179849692713"+id+"\n")),
			core.WriteFile(filepath.Join(dir, "mmc-pack.json"), []byte(`{"components":[{"uid":"net.minecraft","version":"1.21.1"},{"uid":"`+part+`","version":"1"}]}`)),
			core.WriteFile(filepath.Join(dir, "minecraft", "options.txt"), []byte("mine"))); err != nil {
			t.Fatal(err)
		}
	}
	a.places = func() []string { return nil }
	openForm(a, nil)
	s.frame()
	s.click("Import")
	s.click("Prism, MultiMC or Modrinth App")
	s.waitFor("nothing", func() bool { return s.has("No other launcher found") })

	add("3", "Farm", "net.fabricmc.fabric-loader")
	add("2", "Castle", "net.fabricmc.fabric-loader")
	add("1", "Old one", "com.mumfrey.liteloader")
	if err := core.WriteFile(filepath.Join(prism, "prismlauncher.cfg"), nil); err != nil {
		t.Fatal(err)
	}
	a.pickDir = func() (string, error) { return t.TempDir(), nil }
	s.click("Another folder")
	s.waitFor("an explanation", func() bool { return a.toast.bad })
	a.toast = toast{}
	a.pickDir = func() (string, error) { return prism, nil }
	s.click("Another folder")
	s.waitFor("the instances", func() bool { return len(a.imports.list) == 3 && a.imports.list[2].size == 4 && s.has("Import Farm") })
	s.click("Import Farm")
	s.click("Import Old one")
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
		s.save(out, "import")
	}
	s.click("Import 2 instances")
	if a.modal == nil {
		t.Fatal("no warning about what will not work")
	}
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("the dialog", func() bool { return a.modal != nil })
		s.save(out, "import-ask")
	}
	s.click("Go back")
	s.click("Import Old one")
	s.click("Import Castle")
	s.click("Import 2 instances")
	s.waitFor("the copies", func() bool { return len(a.jobs) == 0 && len(a.library.items) == 2 })
	if a.page != pageLibrary || a.toast.bad || !strings.HasPrefix(a.toast.text, "Imported 2 instances") {
		t.Errorf("shows %q", a.toast.text)
	}
	for _, it := range a.library.items {
		if data, err := os.ReadFile(filepath.Join(a.dir.GameDir(it.ID), "options.txt")); err != nil || string(data) != "mine" {
			t.Errorf("%s: %q, %v", it.Name, data, err)
		}
	}
}

// TestOnlyFor chooses loaders that are for one version of the game.
func TestOnlyFor(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	cache := map[string]any{"latest": map[string]string{"release": "1.21.1"},
		"versions": []map[string]string{{"id": "1.21.1", "type": "release"}, {"id": "1.13.2", "type": "release"}, {"id": "1.12.2", "type": "release"}, {"id": "b1.8", "type": "old_beta"}, {"id": "b1.7.3", "type": "old_beta"}}}
	if err := core.WriteJSON(filepath.Join(a.dir.Cache(), "versions.json"), cache); err != nil {
		t.Fatal(err)
	}
	openForm(a, nil)
	s.waitFor("versions", func() bool { return a.form.version == "1.21.1" })
	s.click("Mod loader: None")
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.save(out, "loaders")
	}
	s.click("Babric")
	if a.form.version != "b1.7.3" || !s.has("b1.7.3") || s.has("b1.8") {
		t.Errorf("chose %q", a.form.version)
	}
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
		s.save(out, "babric-form")
	}
	s.click("Mod loader: Babric")
	s.click("Rift")
	if a.form.version != "1.13.2" || s.has("Loader version: Recommended version") {
		t.Errorf("chose %q", a.form.version)
	}
	s.click("Mod loader: Rift")
	s.click("Cleanroom")
	s.click("Create instance")
	s.waitFor("the instance", func() bool {
		return len(a.library.items) == 1 && a.library.items[0].Loader == core.Cleanroom && a.library.items[0].GameVersion == "1.12.2"
	})
	a.discover.fit(a, a.library.items[0])
	if a.discover.loader != "forge" {
		t.Errorf("looks for mods of %q", a.discover.loader)
	}
}

// TestMadeFor offers only the versions of the game that a loader is made for.
func TestMadeFor(t *testing.T) {
	list := `{"latest":{"release":"1.21.1"},"versions":[{"id":"1.21.1","type":"release"},{"id":"1.20.1","type":"release"},{"id":"1.8.9","type":"release"},{"id":"1.7.10","type":"release"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, list) }))
	t.Cleanup(server.Close)
	real := mojang.ManifestURL
	t.Cleanup(func() { mojang.ManifestURL = real })
	mojang.ManifestURL = server.URL
	s := newScreen(t, 1)
	a := s.app
	var broken error
	a.loaderGames = func(_ context.Context, l core.Loader) (func(string) bool, error) {
		return func(game string) bool { return l == core.Quilt || game == "1.20.1" || game == "1.8.9" }, broken
	}
	a.settings.Loader = core.Forge
	openForm(a, nil)
	s.waitFor("a version for Forge", func() bool { return a.form.version == "1.20.1" && s.has("1.8.9") })
	if s.has("1.21.1") || s.has("1.7.10") {
		t.Error("offers versions without Forge")
	}
	if a.unsaved() {
		t.Error("counts as changed by the user")
	}
	s.click("Mod loader: Forge")
	s.click("Quilt")
	s.waitFor("all versions", func() bool { return s.has("1.21.1") && s.has("1.7.10") })
	if a.form.version != "1.20.1" {
		t.Errorf("went to %q though Quilt has the other", a.form.version)
	}

	// An instance keeps what it has until the user chooses something else.
	old := core.Instance{ID: "old", Name: "Old", GameVersion: "1.7.10", Loader: core.Forge, LoaderVersion: "1", MemoryMB: 4096}
	openForm(a, &old)
	s.waitFor("the versions", func() bool { return a.form.has != nil && s.has("1.20.1") })
	if a.form.version != "1.7.10" || a.form.number != "1" || !s.has("1.7.10") || s.has("1.21.1") {
		t.Errorf("an old instance shows %q", a.form.version)
	}

	broken = errors.New("no network")
	openForm(a, nil)
	s.waitFor("the error", func() bool { return s.has("The version list did not load") })
	broken = nil
	s.click("Try again")
	s.waitFor("the versions", func() bool { return a.form.version == "1.20.1" && s.has("1.8.9") })

	a.goTo(pageDiscover)
	s.waitFor("the page", func() bool { return len(a.discover.games) == 4 })
	a.discover.loader = string(core.Forge)
	a.discover.pickVersion(a)
	s.waitFor("the menu", func() bool { return s.has("1.20.1") })
	if s.has("1.21.1") || s.has("1.7.10") {
		t.Error("Discover offers versions without Forge")
	}
}

func TestLiteLoader(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	openForm(a, nil)
	a.form.version = "1.21.1"
	s.frame()
	s.click("Mod loader: None")
	s.click("LiteLoader")
	if s.has("Loader version: Recommended version") {
		t.Error("offers versions though there is only one")
	}
	if a.form.version != "1.12.2" {
		t.Errorf("chose %q", a.form.version)
	}
	a.form.version = "1.21.1"
	s.click("Create instance")
	if !a.toast.bad || !strings.Contains(a.toast.text, "1.12.2") || a.form.saving {
		t.Errorf("no word about the version: %q", a.toast.text)
	}
	a.toast = toast{}
	a.form.version = "1.12.2"
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
		s.save(out, "lite-form")
	}
	s.click("Create instance")
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 && a.library.items[0].Loader == core.LiteLoader })
}

// TestSeveralMods selects some of what is installed and changes it at once.
func TestSeveralMods(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.sites = []content.Source{fakeSite{}}
	var got []string
	a.getMods = func(_ context.Context, _ core.Dir, _ content.Source, _ core.Instance, wants []mods.Want, _ *mods.Job) ([]mods.Item, error) {
		for _, w := range wants {
			got = append(got, w.Project.ID)
		}
		return nil, nil
	}
	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	var list []mods.Item
	for i, name := range []string{"Sodium", "Iris Shaders", "Lithium", "Mod Menu"} {
		id := strings.ToLower(strings.Fields(name)[0])
		it := mods.Item{Kind: content.Mod, File: id + ".jar", Site: "Test", Project: id, Title: name, Color: 0x4fae58 + uint32(i)*0x301020, Page: "https://example.org/" + id,
			Version: id + "1", VersionName: id + " 1", Published: time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)}
		if id == "iris" {
			it.Needs = []string{"sodium"}
		}
		list = append(list, it)
		if err := core.WriteFile(filepath.Join(a.dir.GameDir(in.ID), "mods", it.File), []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := core.WriteJSON(a.dir.ContentFile(in.ID), list); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	a.openContents(a.library.items[0])
	s.waitFor("the list", func() bool { return s.has("Use Mod Menu") })
	off := func() (names string) {
		for _, it := range a.contents.items {
			if it.Off {
				names += it.Project + " "
			}
		}
		return names
	}
	picture := func(name string) {
		if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
			s.waitFor("pictures", func() bool { return a.worlds.loading == 0 && a.toast.slide.at == 0 })
			s.save(out, name)
		}
	}
	picture("several-none")

	// Iris stays on and needs Sodium.
	height := func() int { // below the header, as the page may still slide in
		s.waitFor("the page to rest", func() bool { return a.enter.at == 0 && (a.slide.at == 0 || a.slide.at == 100) })
		return s.bounds("Select Sodium").Min.Y - s.bounds("Open folder").Min.Y
	}
	before := height()
	s.click("Select Sodium")
	if at := height(); at != before {
		t.Errorf("the list moved from %d to %d", before, at)
	}
	s.click("Select Lithium")
	if !s.has("2 selected") {
		t.Fatal("nothing tells how many are selected")
	}
	picture("several-two")
	s.click("Turn off")
	if a.modal == nil {
		t.Fatal("no warning")
	}
	picture("several-question")
	s.click("Keep them on")
	if s.frame(); off() != "" {
		t.Fatalf("%s off after all", off())
	}
	// Together with Iris there is nothing to ask.
	s.click("Select Iris Shaders")
	s.click("Turn off")
	if a.modal != nil {
		t.Fatal("warns of a mod that is turned off as well")
	}
	s.waitFor("three to be off", func() bool { return len(strings.Fields(off())) == 3 && !strings.Contains(off(), "mod") })
	picture("several-off")
	s.click("Turn on")
	s.waitFor("all to be on", func() bool { return off() == "" })

	// Escape only clears the selection.
	s.press(key.NameEscape)
	if a.page != pageContents || len(a.contents.picked()) > 0 {
		t.Fatal("Escape does not clear the selection")
	}
	// Select all takes what the search shows.
	a.contents.search.SetText("ium")
	s.frame()
	s.click("Select all")
	if n := len(a.contents.picked()); n != 2 {
		t.Fatalf("selected %d of 2", n)
	}
	s.click("Select nothing")
	a.contents.search.SetText("")
	s.frame()
	s.press("A", key.ModShortcut)
	if n := len(a.contents.picked()); n != 4 {
		t.Fatalf("Ctrl+A selected %d of 4", n)
	}
	s.click("Select nothing")

	s.click("Look for updates")
	s.waitFor("updates", func() bool { return s.has("Update all (4)") })
	s.click("Select Lithium")
	s.click("Select Mod Menu")
	a.toast = toast{}
	picture("several-update")
	s.click("Update (2)")
	s.waitFor("the update", func() bool { return len(a.jobs) == 0 && len(got) > 0 })
	if slices.Sort(got); !slices.Equal(got, []string{"lithium", "mod"}) {
		t.Errorf("updated %v", got)
	}
	s.click("Select nothing")
	if !s.has("Update all (2)") {
		t.Error("the other updates are forgotten")
	}
	// What is removed is no longer updated.
	s.click("Remove Iris Shaders")
	s.click("Move to trash")
	s.waitFor("one update less", func() bool { return s.has("Update all (1)") })
	if a.toast.bad {
		t.Error(a.toast.text)
	}
}
