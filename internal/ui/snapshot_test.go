package ui

import (
	"cmp"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/froyln/tequila-launcher/internal/core"
)

// screen drives an App without a window, using real input events.
type screen struct {
	t      *testing.T
	app    *App
	router input.Router
	ops    op.Ops
	size   image.Point
	scale  float32
	button pointer.Buttons // the primary one if not set
}

func (s *screen) frame() {
	s.ops.Reset()
	s.app.layout(layout.Context{
		Ops:         &s.ops,
		Now:         time.Now(),
		Metric:      unit.Metric{PxPerDp: s.scale, PxPerSp: s.scale},
		Constraints: layout.Exact(s.size),
		Source:      s.router.Source(),
	})
	s.router.Frame(&s.ops)
}

// waitFor draws frames until ok is true.
func (s *screen) waitFor(what string, ok func() bool) {
	s.t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		s.frame()
		if ok() {
			s.frame()
			return
		}
	}
	s.t.Fatalf("timed out waiting for %s", what)
}

// point sends mouse events to what has the given accessible label. A control
// comes before plain text.
func (s *screen) point(label string, kinds ...pointer.Kind) {
	s.t.Helper()
	s.frame()
	nodes := s.router.AppendSemantics(nil)
	slices.SortStableFunc(nodes, func(a, b input.SemanticNode) int {
		return cmp.Compare(b.Desc.Class, a.Desc.Class) // unknown is the lowest
	})
	for _, n := range nodes {
		if n.Desc.Label != label {
			continue
		}
		b := n.Desc.Bounds
		at := f32.Pt(float32(b.Min.X+b.Max.X)/2, float32(b.Min.Y+b.Max.Y)/2)
		for _, k := range kinds {
			var buttons pointer.Buttons
			if k == pointer.Press {
				buttons = pointer.ButtonPrimary
				if s.button != 0 {
					buttons = s.button
				}
			}
			s.router.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: buttons, Position: at})
		}
		s.frame()
		s.frame()
		return
	}
	s.t.Fatalf("nothing is labelled %q", label)
}

func (s *screen) click(label string) {
	s.t.Helper()
	s.point(label, pointer.Press, pointer.Release)
}

func (s *screen) write(text string) {
	s.router.Queue(key.EditEvent{Text: text})
	s.frame()
	s.frame()
}

func (s *screen) save(dir, name string) {
	s.t.Helper()
	w, err := headless.NewWindow(s.size.X, s.size.Y)
	if err != nil {
		s.t.Fatal(err)
	}
	defer w.Release()
	s.frame()
	if err := w.Frame(&s.ops); err != nil {
		s.t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: s.size})
	if err := w.Screenshot(img); err != nil {
		s.t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		s.t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		s.t.Fatal(err)
	}
}

func newScreen(t *testing.T, scale float32) *screen {
	a, err := newApp(core.Dir(t.TempDir()), func() {})
	if err != nil {
		t.Fatal(err)
	}
	a.viewSize = image.Pt(160, 90) // painting full size would slow the tests
	s := &screen{t: t, app: a, scale: scale, size: image.Pt(int(1180*scale), int(740*scale))}
	s.waitFor("the library", func() bool { return a.library.loaded })
	return s
}

// TestLibrary uses the main page as a person would.
func TestLibrary(t *testing.T) {
	s := newScreen(t, 1)
	a, l := s.app, &s.app.library
	// A cached version list lets the form work without a network.
	cache := map[string]any{
		"latest":   map[string]string{"release": "1.21.1"},
		"versions": []map[string]string{{"id": "1.21.1", "type": "release"}, {"id": "24w33a", "type": "snapshot"}},
	}
	if err := core.WriteJSON(filepath.Join(a.dir.Cache(), "versions.json"), cache); err != nil {
		t.Fatal(err)
	}
	s.click("New instance")
	s.write("Beans")
	s.waitFor("versions", func() bool { return s.has("1.21.1") })
	s.click("Fabric")
	s.click("Frozen night")
	s.click("Create instance")
	s.waitFor("the instance", func() bool { return a.page == pageLibrary && l.current() != nil })
	beans := l.current().Instance
	if beans.Name != "Beans" || beans.Loader != core.Fabric || beans.Scene != "frost" {
		t.Fatalf("created %+v", beans)
	}

	// Editing starts from the current values and changes only what was touched.
	s.click("Edit")
	s.waitFor("versions", func() bool { return s.has("1.21.1") })
	s.click("Group")
	s.write("Farm")
	s.click("More memory")
	s.click("Save changes")
	s.waitFor("the change", func() bool { return a.page == pageLibrary && l.current().Group == "Farm" })
	beans.Group, beans.MemoryMB = "Farm", beans.MemoryMB+memoryStep
	if got := l.current().Instance; got != beans {
		t.Fatalf("edited to %+v, want %+v", got, beans)
	}

	s.press("D", key.ModShortcut)
	s.waitFor("the copy", func() bool { return len(l.items) == 2 && l.current().Name == "Beans copy" })
	s.press(key.NameLeftArrow)
	if l.current().Name != "Beans" {
		t.Fatal("the left arrow did not select the first instance")
	}
	s.press(key.NameRightArrow)
	if l.current().Name != "Beans copy" {
		t.Fatal("the right arrow did not select the next instance")
	}

	// Keys typed into the search field must not act on the instance.
	s.press("F", key.ModShortcut)
	s.write("copy")
	if !s.has("Beans copy") || s.has("Beans") {
		t.Fatal("the search did not filter")
	}
	s.press(key.NameDeleteForward)
	if a.modal != nil {
		t.Fatal("Delete in the search field asked to remove an instance")
	}
	s.press(key.NameEscape)
	if !s.has("Beans") {
		t.Fatal("Escape did not clear the search")
	}

	s.click("Group Farm")
	if s.has("Beans") {
		t.Fatal("the group did not close")
	}
	s.click("Group Farm")

	s.click("Beans")
	if l.current().Name != "Beans" || a.toast.text == notReady {
		t.Fatal("one click should only select")
	}
	s.click("Beans")
	if a.toast.text != notReady {
		t.Fatal("a double click did not start the game")
	}
	a.toast = toast{}
	s.press(key.NameReturn)
	if a.toast.text != notReady {
		t.Fatal("Enter did not start the game")
	}

	s.rightClick("Beans copy")
	if a.modal == nil || l.current().Name != "Beans copy" {
		t.Fatal("a right click did not open the menu")
	}
	l.menu[3].Click() // the panel has a button with the same name
	s.frame()
	s.frame()
	if a.modal == nil || a.modalAt != nil {
		t.Fatal("no confirmation shown")
	}
	s.press(key.NameEscape)
	if a.modal != nil || len(l.items) != 2 {
		t.Fatal("Escape did not cancel")
	}
	s.press(key.NameDeleteForward)
	l.confirm.Click()
	s.waitFor("the copy to go", func() bool { return a.modal == nil && len(l.items) == 1 && l.current() != nil })
}

func (s *screen) rightClick(label string) {
	s.t.Helper()
	s.button = pointer.ButtonSecondary
	s.click(label)
	s.button = 0
}

func (s *screen) press(name key.Name, mod ...key.Modifiers) {
	e := key.Event{Name: name, State: key.Press}
	for _, m := range mod {
		e.Modifiers |= m
	}
	s.router.Queue(e)
	e.State = key.Release
	s.router.Queue(e)
	s.frame()
	s.frame()
}

func (s *screen) has(label string) bool {
	for _, n := range s.router.AppendSemantics(nil) {
		if n.Desc.Label == label {
			return true
		}
	}
	return false
}

// TestSnapshot saves a picture of every view. It uses the GPU and the network.
func TestSnapshot(t *testing.T) {
	out := os.Getenv("TEQUILA_SNAPSHOT")
	if out == "" {
		t.Skip("set TEQUILA_SNAPSHOT to a folder to save screenshots")
	}
	s := newScreen(t, 1)
	a := s.app
	a.viewSize = image.Pt(1600, 900)
	// Wait for pictures and for the blend between worlds.
	settle := func() {
		s.waitFor("pictures", func() bool {
			return a.worlds.loading == 0 && a.web.loading == 0 && time.Since(a.backdrop.changed) > blend+300*time.Millisecond
		})
	}
	settle()
	s.save(out, "1-empty")

	s.click("New instance")
	s.waitFor("versions", func() bool {
		_, err := os.Stat(filepath.Join(a.dir.Cache(), "versions.json"))
		return err == nil
	})
	a.form.seed, a.form.scene = 1, 2
	settle()
	s.save(out, "2-create")
	s.click("Cancel")

	for i, in := range []core.Instance{
		{Name: "Cobblemon with friends", Loader: core.Fabric, GameVersion: "1.21.1", Scene: "meadow"},
		{Name: "All the Mods 10", Loader: core.NeoForge, GameVersion: "1.21.1", Scene: "isles"},
		{Name: "Vanilla", Loader: core.Vanilla, GameVersion: "26.4.1", Scene: "agave"},
		{Name: "Create: Above and Beyond, my long winter world", Loader: core.Forge, GameVersion: "1.16.5", Scene: "frost"},
		{Name: "RLCraft", Loader: core.Forge, GameVersion: "1.12.2", Scene: "ember"},
		{Name: "Skyblock", Loader: core.Quilt, GameVersion: "1.20.1", Scene: "islands"},
		{Name: "Better MC", Loader: core.NeoForge, GameVersion: "1.21.1", Scene: "cherry"},
	} {
		in.MemoryMB, in.Seed = 4096, uint32(i+2)
		if _, err := a.dir.CreateInstance(in); err != nil {
			t.Fatal(err)
		}
	}
	a.library.reload(a)
	s.waitFor("instances", func() bool { return len(a.library.items) == 7 })
	for i := range 38 { // something to count
		mods := filepath.Join(a.dir.GameDir("cobblemon-with-friends"), "mods", string(rune('a'+i))+".jar")
		if err := os.WriteFile(mods, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.library.reload(a)
	settle()
	s.save(out, "3-no-groups")
	for id, group := range map[string]string{
		"cobblemon-with-friends": "With friends", "better-mc": "With friends", "rlcraft": "Hard ones", "skyblock": "Hard ones",
	} {
		for _, it := range a.library.items {
			if it.ID == id {
				it.Group = group
				if err := a.dir.SaveInstance(it.Instance); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	a.library.reload(a)
	for i, name := range []string{"Vanilla", "Cobblemon with friends", "Create: Above and Beyond, my long winter world"} {
		s.click(name)
		s.point("Duplicate", pointer.Move)
		settle()
		s.save(out, "3-library-"+string(rune('a'+i)))
	}
	a.library.play.Click()
	s.frame()
	settle()
	s.save(out, "4-toast")
	s.rightClick("Better MC")
	settle()
	s.save(out, "4-menu")
	s.press(key.NameEscape)
	s.press(key.NameDeleteForward)
	s.save(out, "4-trash")
	s.press(key.NameEscape)
	s.click("Edit")
	settle()
	s.save(out, "5-edit")
	s.click("Cancel")

	s.click("Discover")
	s.waitFor("results", func() bool { return len(a.discover.hits) > 0 })
	settle()
	s.save(out, "6-discover")
	s.click("Sodium")
	s.waitFor("project versions", func() bool { return !a.discover.versionsBusy })
	settle()
	s.save(out, "7-details")

	s.click("Settings")
	s.save(out, "8-settings")

	// The smallest window allowed.
	s.size = image.Pt(960, 620)
	s.click("Instances")
	settle()
	s.save(out, "9-small-library")
	s.click("New instance")
	settle()
	s.save(out, "9-small-create")
	s.size = image.Pt(1920, 1080)
	s.click("Cancel")
	settle()
	s.save(out, "9-large-library")
}
