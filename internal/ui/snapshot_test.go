package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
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
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		s.frame()
		if ok() {
			s.frame()
			return
		}
	}
	s.t.Fatalf("timed out waiting for %s", what)
}

// click presses the control with the given accessible label.
func (s *screen) click(label string) {
	s.t.Helper()
	s.frame()
	for _, n := range s.router.AppendSemantics(nil) {
		if n.Desc.Label == label {
			b := n.Desc.Bounds
			at := f32.Pt(float32(b.Min.X+b.Max.X)/2, float32(b.Min.Y+b.Max.Y)/2)
			for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
				buttons := pointer.ButtonPrimary
				if k == pointer.Release {
					buttons = 0
				}
				s.router.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: buttons, Position: at})
			}
			s.frame()
			s.frame()
			return
		}
	}
	s.t.Fatalf("nothing is labelled %q", label)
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
	s := &screen{t: t, app: a, scale: scale, size: image.Pt(int(1120*scale), int(720*scale))}
	s.waitFor("the library", func() bool { return a.library.loaded })
	return s
}

// TestCreateAndTrash uses the interface as a person would.
func TestCreateAndTrash(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	// A cached version list lets the dialog work without a network.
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
	s.click("Create instance")
	s.waitFor("the instance", func() bool { return a.modal == nil && a.library.current() != nil })
	if got := a.library.current(); got.Name != "Beans" || got.Loader != core.Fabric {
		t.Fatalf("created %+v", got.Instance)
	}

	s.click("Move to trash")
	if a.modal == nil {
		t.Fatal("no confirmation shown")
	}
	s.router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	s.frame()
	if a.modal != nil || len(a.library.items) != 1 {
		t.Fatal("Escape did not cancel")
	}
	s.click("Move to trash")
	a.library.confirm.Click() // both buttons have the same label
	s.waitFor("an empty library", func() bool { return a.modal == nil && len(a.library.items) == 0 })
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
	s.save(out, "library-empty")

	s.click("New instance")
	s.waitFor("versions", func() bool {
		_, err := os.Stat(filepath.Join(a.dir.Cache(), "versions.json"))
		return err == nil
	})
	s.save(out, "create")
	s.click("Cancel")

	for _, in := range []core.Instance{
		{Name: "Vanilla", Loader: core.Vanilla, GameVersion: "26.4.1"},
		{Name: "All the Mods 10", Loader: core.NeoForge, GameVersion: "1.21.1"},
		{Name: "Cobblemon with friends", Loader: core.Fabric, GameVersion: "1.21.1"},
		{Name: "Create: Above and Beyond, my long winter world", Loader: core.Forge, GameVersion: "1.16.5"},
		{Name: "Performance test", Loader: core.Fabric, GameVersion: "26.4.1"},
		{Name: "RLCraft", Loader: core.Forge, GameVersion: "1.12.2"},
		{Name: "Skyblock", Loader: core.Quilt, GameVersion: "1.20.1"},
		{Name: "Better MC", Loader: core.NeoForge, GameVersion: "1.21.1"},
	} {
		in.MemoryMB = 4096
		if _, err := a.dir.CreateInstance(in); err != nil {
			t.Fatal(err)
		}
	}
	a.library.reload(a)
	s.waitFor("instances", func() bool { return len(a.library.items) == 8 })
	s.save(out, "library-grid")
	s.click("Skyblock")
	s.click("Show as list")
	s.save(out, "library-list")
	s.click("Move to trash")
	s.save(out, "trash")
	a.modal = nil

	s.click("Discover")
	s.waitFor("results", func() bool { return len(a.discover.hits) > 0 })
	s.waitFor("icons", func() bool { return a.icons.loading == 0 })
	s.save(out, "discover")
	s.click("Sodium")
	s.waitFor("project versions", func() bool { return !a.discover.versionsBusy })
	s.save(out, "discover-details")

	s.click("Settings")
	s.save(out, "settings")
}
