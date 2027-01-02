package ui

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	typeface "github.com/go-text/typesetting/font"

	"github.com/froyln/tequila-launcher/internal/auth"
	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/launch"
	"github.com/froyln/tequila-launcher/internal/mojang"
	"github.com/froyln/tequila-launcher/internal/scene"
	"github.com/froyln/tequila-launcher/internal/themes"
)

// compare checks a picture of the graphics card against our own, where we have
// one.
var compare func(s *screen, name string, want *image.RGBA)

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
	s.app.window(layout.Context{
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
		s.at(at, kinds...)
		return
	}
	s.t.Fatalf("nothing is labelled %q", label)
}

// at sends mouse events to a point of the window.
func (s *screen) at(at f32.Point, kinds ...pointer.Kind) {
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
}

// click waits for the panel to stand still first, as a person would.
func (s *screen) click(label string) {
	s.t.Helper()
	s.waitFor("the panel to rest", func() bool {
		now, want := time.Now(), float32(0)
		if s.app.panelWanted(now) {
			want = 100
		}
		return s.app.slide.at == want && !now.Before(s.app.library.openAt)
	})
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
	if compare != nil {
		compare(s, name, img)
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

// saveDuring saves a picture shortly after the last input, mid-animation.
func (s *screen) saveDuring(dir, name string) {
	time.Sleep(90 * time.Millisecond)
	s.save(dir, name)
}

// signedIn adds an account with a session, and makes it the active one.
func signedIn(a *App, name, id string) {
	a.settings.AddAccount(name, id)
	a.keepSession(auth.Session{Account: auth.Account{Name: name, UUID: id}, Token: "secret of " + name})
}

func newScreen(t *testing.T, scale float32) *screen {
	a, err := newApp(core.Dir(t.TempDir()), func() {})
	if err != nil {
		t.Fatal(err)
	}
	a.viewSize = image.Pt(160, 90) // painting full size would slow the tests
	signedIn(a, "Player", "player")
	// The store of themes and the account services are never asked.
	a.themeOffers = func(context.Context) ([]themes.Offer, error) { return nil, nil }
	a.renew = func(context.Context, string) (auth.Session, error, error) {
		return auth.Session{}, nil, auth.ErrExpired
	}
	a.forget = func(string) error { return nil }
	a.fetchWardrobe = func(context.Context, string) (mojang.Wardrobe, error) { return mojang.Wardrobe{}, nil }
	a.fetchWorn = func(context.Context, string) (mojang.Worn, error) { return mojang.Worn{}, errors.New("nobody") }
	a.wearSkin = func(context.Context, string, []byte, bool) error { return nil }
	a.wearCape = func(context.Context, string, string) error { return nil }
	a.settings.Downloads = t.TempDir() // not the real one
	a.loaderGames = func(context.Context, core.Loader) (func(string) bool, error) {
		return func(string) bool { return true }, nil
	}
	a.startGame = func(context.Context, core.Dir, core.Instance, launch.Player, *launch.Progress) (process, string, error) {
		return newFakeGame(), "1.2.3", nil
	}
	t.Cleanup(func() { // or it could still write to the folder while that is removed
		done := make(chan struct{})
		go func() { a.work.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second): // such as for a game that runs on
		}
	})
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
	s.click("Make an instance")
	s.write("Beans")
	s.waitFor("versions", func() bool { return s.has("1.21.1") })
	s.click("Mod loader: None")
	s.click("Fabric")
	s.click("Frozen night")
	s.waitFor("the loader to answer", func() bool { return a.form.ready() }) // the button is grey until then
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
	s.click("Search instances")
	if l.current() == nil {
		t.Fatal("clicking a heading or the search field deselected the instance")
	}

	s.click("Beans")
	if l.current().Name != "Beans" || len(a.runs) > 0 {
		t.Fatal("one click should only select")
	}
	s.click("Beans")
	if s.played() != "Beans" {
		t.Fatal("a double click did not start the game")
	}
	s.press(key.NameReturn)
	if s.played() != "Beans" {
		t.Fatal("Enter did not start the game")
	}

	s.rightClick("Beans copy")
	if a.modal == nil || l.current().Name != "Beans copy" {
		t.Fatal("a right click did not open the menu")
	}
	l.menu[10].Click() // the panel has a button with the same name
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
	a.yes.Click()
	s.waitFor("the copy to go", func() bool { return a.modal == nil && len(l.items) == 1 })
	s.waitFor("the panel to leave", func() bool { return !s.has("Edit") })

	// The panel opens for a selection, and a click beside the tiles closes it.
	s.click("Beans")
	s.waitFor("the panel", func() bool { return a.slide.at == 100 && time.Since(l.lastAt) > doubleClick })
	s.at(f32.Pt(400, 600), pointer.Press, pointer.Release)
	if l.current() != nil {
		t.Fatal("clicking beside the instances did not deselect")
	}
	// Not at once, as the clock of Windows may not have moved yet.
	s.waitFor("the panel to be on its way out", func() bool { return a.slide.at > 0 && a.slide.at < 100 })
	s.waitFor("the panel to leave", func() bool { return !s.has("Edit") })
	s.quiet()
}

// quiet fails if the interface keeps asking for frames with nothing going on.
func (s *screen) quiet() {
	s.t.Helper()
	s.app.toast = toast{}
	s.waitFor("everything to come to rest", func() bool {
		_, busy := s.router.WakeupTime()
		return !busy
	})
}

// TestDoubleClick opens the panel with the first click, which moves the tiles
// away from under the mouse. The second must still start what was clicked.
func TestDoubleClick(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	names := []string{"One", "Two", "Three", "Four", "Five", "Six"}
	for _, name := range names {
		if _, err := a.dir.CreateInstance(core.Instance{Name: name, GameVersion: "1.21.1", Loader: core.Vanilla, MemoryMB: 4096}); err != nil {
			t.Fatal(err)
		}
	}
	a.library.reload(a)
	s.waitFor("the instances", func() bool { return len(a.library.items) == len(names) })
	for _, name := range names {
		a.library.selected, a.toast = "", toast{}
		s.click(name)
		s.waitFor("the panel to start", func() bool { return a.slide.at > 0 })
		s.at(a.library.lastIn, pointer.Press, pointer.Release)
		if got := s.played(); got != name || a.library.current().Name != name {
			t.Errorf("%s: the second click started %q", name, got)
		}
		s.waitFor("the double click to be over", func() bool { return time.Since(a.library.openAt) > doubleClick })
	}
}

// TestLayouts looks at every arrangement the settings allow.
func TestLayouts(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	a.library.selected = in.ID
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return a.library.current() != nil })
	left := func(label string) int {
		s.frame()
		for _, n := range s.router.AppendSemantics(nil) {
			if n.Desc.Label == label && n.Desc.Class == semantic.Button {
				return n.Desc.Bounds.Min.X
			}
		}
		t.Fatalf("nothing is labelled %q", label)
		return 0
	}
	open := func() bool { return a.slide.at == 100 }
	s.waitFor("the panel", open)
	if left("Edit") < left("Beans") {
		t.Fatal("the panel should start on the right")
	}
	// Panel and tabs must never share space, whatever the side and size.
	apart := func() {
		t.Helper()
		s.frame()
		panel := a.panel
		for _, n := range s.router.AppendSemantics(nil) {
			for _, tab := range tabs {
				if n.Desc.Label == tab.name && n.Desc.Class == semantic.Button && n.Desc.Bounds.Min.Y < 60 && n.Desc.Bounds.Overlaps(panel) {
					t.Errorf("window %v: the tab %s lies on the panel", s.size, tab.name)
				}
			}
		}
	}
	normal, smallest := s.size, image.Pt(960, 620)
	for _, size := range []image.Point{normal, smallest} {
		s.size = size
		apart()
	}
	s.click("Settings")
	s.click("Side bar")
	s.waitFor("the preview", open)
	a.prefs.side.clicks[1].Click() // to the left
	s.frame()
	s.click("Instances")
	apart()
	s.waitFor("the panel on the left", open)
	apart()
	s.size = normal
	apart()
	if left("Edit") > left("Beans") {
		t.Fatal("the panel did not move to the left")
	}
	s.click("Settings")
	a.prefs.parts[1].Click() // memory
	s.frame()
	if !slices.Equal(a.settings.PanelHide, []string{"memory"}) {
		t.Fatalf("hidden parts: %v", a.settings.PanelHide)
	}
	s.click("Off")
	s.click("Look")
	s.click("Small")
	a.prefs.tabs.clicks[0].Click() // "Left" is used twice
	s.frame()
	s.click("Instances")
	if s.has("Edit") || left("Settings") > left("Beans") {
		t.Fatal("the panel is not hidden or the tabs did not move")
	}
	s.click("Beans") // Play moves to the instance
	s.click("Play Beans")
	if s.played() != "Beans" {
		t.Fatal("Play on the instance does nothing")
	}
	if got, err := a.dir.LoadSettings(); err != nil || got.Panel != "hidden" || got.Tabs != "left" || got.Tiles != "small" {
		t.Fatalf("saved %+v, %v", got, err)
	}
	s.click("Settings")
	s.click("150%")
	s.click("Emerald")
	if a.settings.Scale != 150 || gold != rgb(0x4fe07f) {
		t.Fatal("size or colour did not change")
	}
	s.click("Gold")
	a.prefs.list.ScrollTo(100) // what a large size moves out of sight
	s.click("Animate")
	if !a.settings.Calm {
		t.Fatal("the checkbox for animations was out of reach")
	}
	s.click("Instances")
	s.router.WakeupTime() // forget requests from before
	s.frame()
	if _, busy := s.router.WakeupTime(); busy {
		t.Fatal("something moves although animations are off")
	}
}

func TestSkinsAndShots(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	// Signed out, a skin or cape is only noted.
	a.settings.Account, a.settings.AccountID, a.settings.Accounts = "", "", nil
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(img, img.Bounds(), image.NewUniform(gold), image.Point{}, draw.Src)
	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	answer := []byte("not a skin")
	a.pick = func(...string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(answer)), nil }
	s.click("Skins")
	s.waitFor("the folder of skins", func() bool { return a.skins.loaded })
	s.click("Choose a file")
	s.waitFor("the refusal", func() bool { return a.toast.bad })
	answer = file.Bytes()
	s.click("Choose a file")
	s.waitFor("the skin", func() bool { return len(a.skins.items) == 1 && a.skins.model != nil })
	s.click("Use this skin")
	if a.settings.Skin != "skin.png" || !slices.Equal(a.settings.RecentSkins, []string{"skin.png"}) {
		t.Fatalf("the skin in use is %q", a.settings.Skin)
	}
	s.quiet()
	drawn := a.skins.drawn
	s.frame()
	if a.skins.drawn != drawn || !drawn.smooth {
		t.Fatal("the player at rest should be smooth and painted once")
	}

	// A look from someone's past is only saved when it is used.
	var other, cape bytes.Buffer
	draw.Draw(img, img.Bounds(), image.NewUniform(brick), image.Point{}, draw.Src)
	if err := errors.Join(png.Encode(&other, img), png.Encode(&cape, image.NewNRGBA(image.Rect(0, 0, 64, 32)))); err != nil {
		t.Fatal(err)
	}
	k := &a.skins
	s.click("From a player")
	k.who, k.past = "Beans", []*lookItem{{name: "Beans", data: other.Bytes()}}
	k.capes = []*lookItem{{name: "Bean Con", data: cape.Bytes()}}
	s.frame()
	k.past[0].click.Click()
	s.waitFor("the old skin", func() bool { return k.selected == k.past[0] && k.base != nil })
	if len(k.items) != 1 {
		t.Fatal("looking at a skin saved it")
	}
	s.click("Use this skin")
	s.waitFor("it to be used", func() bool { return a.settings.Skin == "beans.png" && len(k.items) == 2 })
	s.click("Capes")
	s.click("Bean Con")
	s.waitFor("the cape", func() bool { return k.model.Cape != nil })
	s.click("Use this cape")
	if a.settings.Cape != "bean-con.png" {
		t.Fatalf("the cape in use is %q", a.settings.Cape)
	}
	if s.has("Elytra") {
		t.Fatal("offers an elytra that the cape does not have")
	}

	// Most come with a picture for the elytra, which hangs in the same place.
	wings := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	draw.Draw(wings, image.Rect(1, 1, 11, 17), image.NewUniform(brick), image.Point{}, draw.Src)
	draw.Draw(wings, image.Rect(24, 0, 44, 2), image.NewUniform(brick), image.Point{}, draw.Src)
	draw.Draw(wings, image.Rect(22, 2, 46, 22), image.NewUniform(brick), image.Point{}, draw.Src)
	draw.Draw(wings, image.Rect(38, 6, 42, 18), image.NewUniform(gold), image.Point{}, draw.Src)
	cape.Reset()
	if err := png.Encode(&cape, wings); err != nil {
		t.Fatal(err)
	}
	k.capes = append(k.capes, &lookItem{name: "Winged", data: cape.Bytes()})
	s.frame()
	s.click("Winged")
	s.waitFor("the switch", func() bool { return s.has("Elytra") })
	if k.model.Elytra {
		t.Fatal("starts with the elytra")
	}
	s.click("Elytra")
	if !k.model.Elytra || k.cape.name != "Winged" {
		t.Fatal("does not show the elytra")
	}
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("pictures", func() bool { return a.worlds.loading == 0 && a.local.loading == 0 && k.drawn.smooth })
		s.save(out, "elytra")
		was := s.size
		s.size = image.Pt(960, 620)
		s.frame()
		s.waitFor("the player to rest", func() bool { return k.drawn.smooth })
		s.save(out, "elytra-small")
		s.size = was
	}
	s.click("Cape")
	if k.model.Elytra {
		t.Fatal("does not go back to the cape")
	}
	s.click("No cape")
	s.click("Wear no cape")
	if a.settings.Cape != "" || k.model.Cape != nil {
		t.Fatal("the cape did not come off")
	}

	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.png", "b.png"} {
		if err := core.WriteFile(filepath.Join(a.dir.GameDir(in.ID), "screenshots", name), file.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	s.click("Screenshots")
	s.waitFor("the screenshots", func() bool { return len(a.shots.shown) == 2 })
	if err := os.Chtimes(filepath.Join(a.dir.GameDir(in.ID), "screenshots", "a.png"), time.Time{}, time.Date(2020, 5, 1, 0, 0, 0, 0, time.Local)); err != nil {
		t.Fatal(err)
	}
	a.shots.reload(a)
	s.waitFor("the dates", func() bool { return a.shots.shown[1].Taken.Year() == 2020 })
	s.click("Sort: Instance")
	s.click("Oldest")
	s.frame()
	if a.shots.shown[0].Taken.Year() != 2020 || a.settings.ShotSort != "old" {
		t.Error("the oldest screenshot is not first")
	}
	s.click("Sort: Oldest")
	s.click("Instance")
	s.frame()
	s.frame()
	a.shots.shown[0].click.Click()
	s.frame()
	first := a.shots.open
	s.frame()
	s.press(key.NameRightArrow)
	if first == "" || a.shots.open == first {
		t.Fatal("the right arrow did not show the next screenshot")
	}
	s.press(key.NameDeleteForward)
	a.yes.Click()
	s.waitFor("one to go", func() bool { return len(a.shots.items) == 1 && a.shots.open == first })
	s.press(key.NameEscape)
	if a.shots.open != "" {
		t.Fatal("Escape did not close the screenshot")
	}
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
// testGIF has a red and then a green frame. The second covers only a part.
func testGIF(t *testing.T) []byte {
	pal := color.Palette{color.Transparent, color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}}
	a, b := image.NewPaletted(image.Rect(0, 0, 40, 60), pal), image.NewPaletted(image.Rect(10, 10, 20, 20), pal)
	draw.Draw(a, a.Rect, image.NewUniform(pal[1]), image.Point{}, draw.Src)
	draw.Draw(b, b.Rect, image.NewUniform(pal[2]), image.Point{}, draw.Src)
	var out bytes.Buffer
	if err := gif.EncodeAll(&out, &gif.GIF{Image: []*image.Paletted{a, b}, Delay: []int{4, 4}, Disposal: []byte{gif.DisposalNone, gif.DisposalNone}}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestGIF(t *testing.T) {
	data := testGIF(t)
	if ext, err := checkPicture(data); err != nil || ext != ".gif" {
		t.Fatalf("got %q, %v", ext, err)
	}
	for n := range len(data) { // must not panic or accept half a file
		if _, err := checkPicture(data[:n]); err == nil {
			t.Fatalf("accepted the first %d of %d bytes", n, len(data))
		}
	}
	if err := checkGIF(data, 5000, 10); err == nil {
		t.Error("accepted a huge GIF")
	}

	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	m := &movie{gif: g}
	for i, green := range []uint8{0, 255, 0, 255} { // twice around
		wait := m.step()
		if c := m.canvas; c.RGBAAt(0, 0).R != 255 || c.RGBAAt(15, 15).G != green || wait != 40*time.Millisecond {
			t.Fatalf("frame %d is wrong", i)
		}
	}

	s := newScreen(t, 1)
	a := s.app
	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	a.library.selected = in.ID
	a.library.reload(a)
	a.pick = func(...string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
	s.click("Settings")
	s.click("Side bar")
	s.click("My picture") // asks for one at once
	s.waitFor("the GIF to move", func() bool {
		return a.settings.Picture != "" && a.movie != nil && a.movie.gif != nil && a.movie.next == 2
	})
	s.waitFor("it to start over", func() bool { return a.movie.next == 1 })
	a.away = true
	s.quiet()
	a.away = false
	s.click("Play them")
	s.quiet()
	if a.movie != nil {
		t.Fatal("a GIF that does not play uses memory")
	}
	if got := a.sight(); got.own == "" {
		t.Fatal("the picture is gone")
	}
}

// TestCurseForge checks that the site explains itself without a key.
func TestCurseForge(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.settings.Source = "CurseForge"
	s.click("Discover")
	if !s.has("Get a key") || a.discover.loading {
		t.Fatal("no key was asked for")
	}
	s.press("F", key.ModShortcut)
	a.discover.kind.index = 1
	s.click("Site: CurseForge")
	s.click("FTB")
	if a.discover.kindNow(a) != content.Modpack || a.discover.locked(a) {
		t.Fatal("the site did not change")
	}
}

// TestMinimal checks that the plain design offers the same things.
func TestMinimal(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	s.click("Settings")
	s.click("Minimal")
	if got, err := a.dir.LoadSettings(); err != nil || got.Design != "minimal" || !a.minimal() {
		t.Fatalf("saved %+v, %v", got, err)
	}
	s.click("Instances")
	s.click("Beans")
	s.waitFor("the panel", func() bool { return a.slide.at == 100 })
	for _, name := range []string{"Play Beans", "Edit", "Open folder", "Screenshots", "Move to trash"} {
		if !s.has(name) {
			t.Errorf("%s is missing", name)
		}
	}
	s.click("Duplicate")
	s.waitFor("the copy", func() bool { return len(a.library.items) == 2 })
	if a.library.selected == "" || in.ID == "" {
		t.Error("nothing is selected")
	}
	s.quiet()
	for name := range a.worlds.items {
		if strings.Contains(name, fmt.Sprintf("-%d-v", a.viewSize.X)) {
			t.Error("a large world was painted for nothing")
		}
	}
	s.click("Settings")
	s.click("Worlds")
	if a.minimal() {
		t.Error("the first design did not come back")
	}
}

// seven makes instances to look at.
func (s *screen) seven() {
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
		if _, err := s.app.dir.CreateInstance(in); err != nil {
			s.t.Fatal(err)
		}
	}
}

// TestSnapshotMinimal saves pictures of the plain design.
// TestGroups checks the order of instances, and that small groups share a line
// that the arrow keys can walk through.
func TestGroups(t *testing.T) {
	s := newScreen(t, 1)
	a, l := s.app, &s.app.library
	for i, in := range []core.Instance{{Name: "A", Group: "One"}, {Name: "B", Group: "One"}, {Name: "C", Group: "Two"}, {Name: "D"}, {Name: "E"}} {
		in.GameVersion, in.Loader, in.MemoryMB = "1."+strconv.Itoa(8+i), core.Vanilla, 4096
		if _, err := a.dir.CreateInstance(in); err != nil {
			t.Fatal(err)
		}
	}
	l.reload(a)
	s.waitFor("the instances", func() bool { return len(l.items) == 5 })
	names := func() (all string) {
		for _, ln := range l.lines {
			if all != "" && ln.heading {
				all += "/"
			}
			for _, it := range ln.items {
				all += it.Name
			}
		}
		return all
	}
	l.arrange(l.sorted(a), 5, 2, nil, nil)
	if got := names(); got != "ABC/DE" {
		t.Errorf("five columns: %s", got)
	}
	l.selected = "c"
	l.move(0, 1)
	if l.current().Name != "E" { // C is in the third column, E the nearest
		t.Errorf("down went to %s", l.current().Name)
	}
	l.move(-1, 0)
	l.move(-1, 0)
	if l.current().Name != "C" {
		t.Errorf("left went to %s", l.current().Name)
	}
	l.arrange(l.sorted(a), 2, 2, nil, nil)
	if got := names(); got != "AB/C/DE" {
		t.Errorf("two columns: %s", got)
	}
	l.arrange(l.sorted(a), 5, 2, nil, []string{"One"})
	if got := names(); got != "CDE" {
		t.Errorf("closed: %s", got)
	}
	l.selected = "c"
	l.search.SetText("1.8")
	if l.current() != nil {
		t.Error("the search hides C, but Play and Delete would still reach it")
	}
	l.search.SetText("")
	if l.current() == nil {
		t.Error("C should be selected again after the search")
	}
	s.click("Sort: Name")
	s.click("Version")
	if got := names(); got != "BAC/ED" && got != "BACED" {
		t.Errorf("by version: %s", got)
	}
	if saved, err := a.dir.LoadSettings(); err != nil || saved.Sort != "version" {
		t.Errorf("saved %q, %v", saved.Sort, err)
	}
}

// TestToastCoversNothing fills a small window with instances and shows a message.
func TestToastCoversNothing(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	s.size = image.Pt(960, 620)
	a.settings.Tiles, a.settings.Panel = "huge", "hidden"
	s.seven()
	a.library.reload(a)
	s.waitFor("the instances", func() bool { return len(a.library.items) == 7 })
	a.say("Something happened.")
	s.waitFor("the message", func() bool { return a.toast.tall > 0 && a.toast.slide.at == 0 })
	var message image.Rectangle
	nodes := s.router.AppendSemantics(nil)
	for _, n := range nodes {
		if n.Desc.Label == "Dismiss message" {
			message = n.Desc.Bounds
		}
	}
	if message.Empty() {
		t.Fatal("there is no message")
	}
	if page := s.size.Y - a.toast.tall; message.Min.Y < page {
		t.Errorf("the page ends at %d, the message starts at %d", page, message.Min.Y)
	}
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"Sodium": "Sodium", "\U0001F5E1\uFE0F Swords": "Swords", "a \U0001F9D9\u200d\u2642\uFE0F b": "a b",
		"\u0645\u06cc\u200c\u0631": "\u0645\u06cc\u200c\u0631", "Pokémon ™": "Pokémon ™", "魔法": "魔法",
	} {
		if got := plain(in); got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
}

// TestInstanceSizes goes through the sizes in both designs.
func TestInstanceSizes(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.settings.Panel = "hidden"
	s.seven()
	a.library.reload(a)
	s.waitFor("the instances", func() bool { return len(a.library.items) == 7 })
	out := os.Getenv("TEQUILA_SNAPSHOT")
	for _, design := range []string{"Worlds", "Minimal"} {
		last := 0
		for _, size := range []string{"Tiny", "Small", "Medium", "Large", "Huge"} {
			s.click("Settings")
			s.click("Look")
			s.click(design)
			s.click(size)
			s.click("Instances")
			s.click("RLCraft")
			for _, n := range s.router.AppendSemantics(nil) {
				if n.Desc.Label == "RLCraft" && n.Desc.Class == semantic.Button {
					if n.Desc.Bounds.Dx() <= last {
						t.Errorf("%s, %s: not larger than the size before", design, size)
					}
					last = n.Desc.Bounds.Dx()
				}
			}
			a.toast = toast{}
			s.click("Play RLCraft")
			if s.played() != "RLCraft" {
				t.Errorf("%s, %s: Play does nothing", design, size)
			}
			if out != "" {
				a.toast = toast{}
				s.waitFor("pictures", func() bool { return a.worlds.loading == 0 && time.Since(a.backdrop.changed) > blend })
				s.save(out, "s-"+design+"-"+size)
			}
		}
	}
}

func TestSnapshotMinimal(t *testing.T) {
	out := os.Getenv("TEQUILA_SNAPSHOT")
	if out == "" {
		t.Skip("set TEQUILA_SNAPSHOT to a folder to save screenshots")
	}
	s := newScreen(t, 1)
	a := s.app
	a.settings.Design = "minimal"
	settle := func() {
		s.waitFor("pictures", func() bool {
			return (a.slide.at == 0 || a.slide.at == 100) && !time.Now().Before(a.library.openAt) && a.worlds.loading == 0 && a.web.loading == 0 && a.local.loading == 0 && time.Since(a.backdrop.changed) > blend+300*time.Millisecond
		})
	}
	settle()
	s.save(out, "m-empty")
	s.seven()
	a.library.reload(a)
	s.waitFor("instances", func() bool { return len(a.library.items) == 7 })
	for i, it := range a.library.items {
		it.Group = []string{"", "Modpacks", "Modpacks"}[i%3]
		if err := a.dir.SaveInstance(it.Instance); err != nil {
			t.Fatal(err)
		}
	}
	a.library.reload(a)
	s.click("Skyblock")
	s.waitFor("the panel", func() bool { return s.has("Duplicate") })
	s.point("Duplicate", pointer.Move)
	settle()
	s.save(out, "m-library")
	s.rightClick("Better MC")
	settle()
	s.save(out, "m-menu")
	s.press(key.NameEscape)
	s.press(key.NameDeleteForward)
	s.save(out, "m-dialog")
	s.press(key.NameEscape)
	s.click("Edit")
	s.waitFor("versions", func() bool { return len(a.form.shown) > 0 })
	settle()
	s.save(out, "m-form")
	s.click("Cancel")

	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(img, img.Bounds(), image.NewUniform(brick), image.Point{}, draw.Src)
	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	a.pick = func(...string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(file.Bytes())), nil }
	s.click("Skins")
	s.click("Choose a file")
	s.waitFor("the skin", func() bool { return a.skins.model != nil })
	settle()
	s.save(out, "m-skins")
	s.click("Discover")
	s.waitFor("results", func() bool { return len(a.discover.hits) > 0 && len(a.discover.groups[a.discover.shelf(a)]) > 0 })
	a.discover.hits[0].click.Click()
	s.frame()
	s.waitFor("project versions", func() bool { return a.discover.project != nil && !a.discover.versionsBusy })
	settle()
	s.save(out, "m-discover")
	s.click("Settings")
	settle()
	s.save(out, "m-settings")
	a.prefs.section.clicks[sectionPanel].Click()
	s.frame()
	settle()
	s.save(out, "m-settings-panel")
	a.settings.Panel = "hidden"
	s.click("Instances")
	s.save(out, "m-off")
	a.settings.Panel = "right"
	s.size = image.Pt(960, 620)
	s.click("Instances")
	settle()
	s.save(out, "m-small")
	a.settings.Tabs, a.settings.Panel, a.settings.Tiles = "left", "right", "large"
	s.size = image.Pt(1280, 800)
	settle()
	s.save(out, "m-side")

	// A narrow window leaves little room beside a control.
	s.size = image.Pt(960, 620)
	s.click("Settings")
	a.prefs.section.index = sectionPanel
	settle()
	s.save(out, "m-narrow-settings")
	s.click("Instances")
	s.click("Edit")
	s.waitFor("versions", func() bool { return len(a.form.shown) > 0 })
	settle()
	s.save(out, "m-narrow-form")
}

func TestSnapshot(t *testing.T) {
	out := os.Getenv("TEQUILA_SNAPSHOT")
	if out == "" {
		t.Skip("set TEQUILA_SNAPSHOT to a folder to save screenshots")
	}
	s := newScreen(t, 1)
	a := s.app
	a.viewSize = image.Pt(1600, 900)
	a.settings.Design = "worlds"
	// Wait for pictures and for the blend between worlds.
	settle := func() {
		s.waitFor("pictures", func() bool {
			return (a.slide.at == 0 || a.slide.at == 100) && !time.Now().Before(a.library.openAt) && a.worlds.loading == 0 && a.web.loading == 0 && a.local.loading == 0 && time.Since(a.backdrop.changed) > blend+300*time.Millisecond
		})
	}
	settle()
	s.save(out, "1-empty")

	s.click("Make an instance")
	s.waitFor("versions", func() bool {
		_, err := os.Stat(filepath.Join(a.dir.Cache(), "versions.json"))
		return err == nil
	})
	a.form.seed, a.form.scene = 1, 2
	a.form.before = a.form.state()
	settle()
	s.save(out, "2-create")
	s.click("Cancel")

	s.seven()
	a.library.reload(a)
	s.waitFor("instances", func() bool { return len(a.library.items) == 7 })
	for i := range 38 { // something to count
		mods := filepath.Join(a.dir.GameDir("cobblemon-with-friends"), "mods", string(rune('a'+i))+".jar")
		if err := os.WriteFile(mods, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.library.reload(a)
	s.waitFor("counts", func() bool { return len(a.library.items) == 7 })
	settle()
	s.save(out, "3-nothing-selected")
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
	s.click("Vanilla")
	s.waitFor("the panel to start", func() bool { return a.slide.at > 25 })
	s.save(out, "3-slide-1")
	s.waitFor("the panel to go on", func() bool { return a.slide.at > 70 })
	s.save(out, "3-slide-2")
	for i, name := range []string{"Vanilla", "Cobblemon with friends", "Create: Above and Beyond, my long winter world"} {
		s.click(name)
		s.waitFor("the panel", func() bool { return s.has("Duplicate") })
		s.point("Duplicate", pointer.Move)
		settle()
		s.save(out, "3-library-"+string(rune('a'+i)))
	}
	a.library.panel[0].Click()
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

	// Painted worlds stand in for screenshots.
	for i, id := range []string{"better-mc", "better-mc", "better-mc", "skyblock", "rlcraft", "rlcraft"} {
		var file bytes.Buffer
		if err := png.Encode(&file, scene.Render(&scene.All[i], 9, 960, 540, 1)); err != nil {
			t.Fatal(err)
		}
		if err := core.WriteFile(filepath.Join(a.dir.GameDir(id), "screenshots", strconv.Itoa(i)+".png"), file.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	s.click("Screenshots")
	s.waitFor("screenshots", func() bool { return len(a.shots.shown) == 6 })
	settle()
	s.save(out, "5-shots")
	a.shots.shown[1].click.Click()
	s.frame()
	s.frame()
	settle()
	s.save(out, "5-viewer")
	s.press(key.NameEscape)

	s.click("Skins")
	settle()
	s.save(out, "5-no-skins")
	for _, player := range []string{"jeb_", "Notch", "Dinnerbone"} {
		a.skins.player.SetText(player)
		s.click("From a player")
		s.waitFor("last time", func() bool { return !a.skins.busy })
		a.skins.player.SetText(player)
		s.click("Look up")
		s.waitFor("the skins of "+player, func() bool { return !a.skins.busy && len(a.skins.past) > 0 && a.skins.who == player })
		s.frame()
		a.skins.past[0].click.Click()
		s.frame()
		s.waitFor("it", func() bool { return a.skins.selected == a.skins.past[0] })
		s.click("Use this skin")
		s.waitFor("it to be used", func() bool { return a.skins.saved(a.settings.Skin) != nil && !a.skins.busy })
	}
	settle()
	s.save(out, "5-player")
	s.click("My skins")
	s.click("jeb")
	settle()
	s.save(out, "5-skins")
	s.click("Capes")
	a.skins.capes[2].click.Click()
	s.frame()
	settle()
	s.quiet()
	s.save(out, "5-capes")

	s.click("Discover")
	s.waitFor("results", func() bool { return len(a.discover.hits) > 0 && len(a.discover.groups[a.discover.shelf(a)]) > 0 })
	settle()
	s.save(out, "6-discover")
	a.discover.hits[0].click.Click()
	s.frame()
	s.waitFor("project versions", func() bool { return a.discover.project != nil && !a.discover.versionsBusy })
	settle()
	s.save(out, "7-details")
	s.click("Close details")
	d := &a.discover
	s.click("Sort: Best match")
	settle()
	s.save(out, "7-sort")
	s.click("Most downloaded")
	d.version, d.loader = "1.21.1", "fabric"
	s.click("Filters (2)")
	s.click("Magic")
	s.waitFor("fewer results", func() bool { return !d.loading && len(d.hits) > 0 })
	settle()
	s.save(out, "7-filtered")
	s.click("Site: Modrinth")
	s.click("CurseForge")
	settle()
	s.save(out, "7-curseforge")
	s.click("Site: CurseForge")
	s.click("FTB")
	s.waitFor("packs", func() bool { return !d.loading && len(d.hits) > 0 })
	settle()
	s.save(out, "7-ftb")
	s.click("Site: FTB")
	s.click("Modrinth")
	s.waitFor("results", func() bool { return !d.loading && len(d.hits) > 0 })

	s.click("Settings")
	settle()
	s.save(out, "8-settings")
	for i, name := range sectionNames[1:] {
		a.prefs.section.clicks[i+1].Click()
		s.frame()
		settle()
		s.save(out, "8-settings-"+strings.ToLower(name))
	}
	a.settings.Panel, a.settings.Tabs, a.settings.Tiles = "left", "left", "small"
	s.click("Instances")
	settle()
	s.save(out, "8-moved")
	a.settings.Tabs = "top"
	settle()
	s.save(out, "8-panel-left")
	a.settings.Panel, a.settings.Tabs, a.settings.Tiles = "hidden", "top", "medium"
	s.save(out, "8-off")
	a.settings.Panel, a.settings.Tiles = "right", "medium"
	s.click("Skyblock")
	s.saveDuring(out, "8-click")

	// The user's own GIF, another colour and a plain background.
	if data, err := os.ReadFile(os.Getenv("TEQUILA_GIF")); err == nil {
		file, err := core.Keep(a.dir.Pictures(), ".gif", data)
		if err != nil {
			t.Fatal(err)
		}
		old := a.settings
		a.settings.Picture, a.settings.PanelPicture, a.settings.PanelWidth = file, "own", "wide"
		a.settings.Accent, a.settings.Plain, a.settings.PanelHide = "diamond", true, []string{"memory", "Duplicate"}
		s.waitFor("the GIF", func() bool { return a.movie != nil && a.movie.gif != nil })
		settle()
		s.save(out, "8-gif")
		a.settings = old
	}

	// The smallest window allowed.
	s.size = image.Pt(960, 620)
	s.click("Instances")
	settle()
	s.save(out, "9-small-library")
	s.click("New instance")
	settle()
	s.save(out, "9-small-create")
	s.click("Discover")
	settle()
	s.save(out, "9-small-discover")
	d.hits[0].click.Click()
	s.frame()
	s.frame()
	s.waitFor("versions", func() bool { return !d.versionsBusy })
	settle()
	s.save(out, "9-small-details")
	s.click("Settings")
	a.prefs.section.clicks[sectionPanel].Click()
	s.frame()
	settle()
	s.save(out, "9-small-settings")
	s.size = image.Pt(1920, 1080)
	s.click("Instances")
	settle()
	s.save(out, "9-large-library")
}

func TestSystemFonts(t *testing.T) {
	th, err := newTheme()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Better MC", "Añejo, 4 GB\n", "Größe…", plain("Fire 🔥 pack")} {
		if th.need(s); len(th.faces) != th.own {
			t.Fatalf("%q does not need the fonts of the system", s)
		}
	}
	var later func()
	th.async = func(work func() func()) { later = work() }
	th.need("机械动力")
	if later == nil || !th.searching {
		t.Fatal("no search for Chinese letters")
	}
	later()
	later = nil
	if th.need("机"); later != nil || th.searching {
		t.Error("searches again")
	}
	found := len(th.faces) - th.own
	if found == 0 {
		t.Skip("this computer has no Chinese font")
	}
	if found != 2 || th.faces[th.own].Face != th.faces[th.own+1].Face {
		for _, f := range th.faces[th.own:] {
			t.Logf("%+v", f.Face.Face().Describe())
		}
		t.Errorf("%d faces for one font", found)
	}
}

func TestFewest(t *testing.T) {
	th, err := newTheme()
	if err != nil {
		t.Fatal(err)
	}
	one, two := th.faces[0].Face.Face(), th.faces[1].Face.Face()
	if got := fewest([]*typeface.Face{one, two}, []rune("añ")); len(got) != 1 || got[0] != two {
		t.Errorf("kept %d fonts with the same letters", len(got))
	}
	if got := fewest([]*typeface.Face{one}, []rune("añ")); len(got) != 1 {
		t.Error("left out the only font")
	}
}

func TestForget(t *testing.T) {
	a, err := newApp(core.Dir(t.TempDir()), func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.work.Wait)
	a.web.frame = 9
	a.web.items = map[string]*picture{
		"seen": {ready: true, used: 9, bytes: 5 << 20}, "small": {ready: true, used: 3, bytes: 100},
		"large": {ready: true, used: 3, bytes: 2 << 20}, "loading": {used: 3},
	}
	a.web.bytes = 7<<20 + 100
	a.rest()
	if a.web.items["large"] != nil || len(a.web.items) != 3 || a.web.bytes != 5<<20+100 {
		t.Errorf("%d bytes in %d pictures", a.web.bytes, len(a.web.items))
	}
	a.away = true
	a.rest()
	if a.web.items["small"] != nil || len(a.web.items) != 2 || a.web.bytes != 5<<20 {
		t.Errorf("away, %d bytes in %d pictures", a.web.bytes, len(a.web.items))
	}
}
