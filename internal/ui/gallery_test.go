package ui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/themes"
	"github.com/froyln/tequila-launcher/internal/web"
)

// Themes for the tests: a light one with round corners, a square dark one with
// outlines, and a raised one with a picture.
var testThemes = map[string]string{
	"light": `{"format":1,"id":"light","name":"Light","author":"Beans","version":1,"colors":{"window":"#eef1f4","panel":"#ffffff",
		"field":"#e3e8ee","button":"#d3dae3","dialog":"#ffffff","shade":"#eef1f4","text":"#17202a","muted":"#566270",
		"accent":"#1e63b5","onAccent":"#ffffff","danger":"#ffb3ab","error":"#a3241c"},"corners":{"controls":20,"cards":28},
		"buttons":"flat","font":"barlow","layout":{"tabs":"top","tiles":"large","panel":"right"}}`,
	"lines": `{"format":1,"id":"lines","name":"Lines","author":"Beans","version":1,"colors":{"window":"#000000","panel":"#080808",
		"field":"#101010","button":"#202020","dialog":"#0c0c0c","shade":"#000000","text":"#d0ffd8","muted":"#70b080",
		"accent":"#40ff70","onAccent":"#002008","danger":"#902020","error":"#ff9080"},"corners":{"controls":0,"cards":0},
		"buttons":"outline","font":"mono","layout":{"tabs":"left","tiles":"small","panel":"hidden"}}`,
	"stones": `{"format":1,"id":"stones","name":"Stones","author":"Beans","version":1,"colors":{"window":"#1c1a1a","panel":"#353231",
		"field":"#1f1d1d","button":"#5c5755","dialog":"#3a3736","shade":"#141212","text":"#ffffff","muted":"#c4bdb8",
		"accent":"#7ecb4f","onAccent":"#10240a","danger":"#a33028","error":"#ffa79c"},"corners":{"controls":0,"cards":0},
		"buttons":"raised","font":"pixel","opacity":0.9,"background":{"picture":"background.png","tile":true,"scale":4,"dim":0.5},
		"layout":{"tabs":"left","tiles":"medium"}}`,
}

func testTheme(t *testing.T, id string) themes.Theme {
	t.Helper()
	th, err := themes.Parse([]byte(testThemes[id]))
	if err != nil {
		t.Fatal(id, err)
	}
	return th
}

// tile is a small picture to repeat.
func tile(t *testing.T) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	draw.Draw(img, img.Rect, image.NewUniform(color.NRGBA{R: 90, G: 86, B: 84, A: 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 7, 16, 9), image.NewUniform(color.NRGBA{R: 50, G: 46, B: 44, A: 255}), image.Point{}, draw.Src)
	return encoded(t, img)
}

func installFixture(t *testing.T, d core.Dir, id string) themes.Theme {
	t.Helper()
	var picture []byte
	th := testTheme(t, id)
	if th.Background != nil {
		picture = tile(t)
	}
	if _, err := themes.Save(d, th, picture); err != nil {
		t.Fatal(err)
	}
	return th
}

// palette is every colour and shape that a theme can change.
func palette() []any {
	return []any{ground, obsidian, hollow, stone, pebble, dialogFace, white, mist, gold, umber, brick, blush,
		cornerControls, cornerCards, cardEdge, buttonStyle, fontName}
}

func same(a, b []any) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// openThemes goes to the themes page and waits for what it reads.
func openThemes(s *screen, installed int) {
	s.t.Helper()
	s.click("Settings")
	s.click("Themes")
	s.waitFor("the themes", func() bool {
		return len(s.app.gallery.installed) == installed && !s.app.gallery.asking
	})
}

func TestWearTheme(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	s.frame()
	own, layout := palette(), core.Layout{Design: a.settings.Design, Tabs: a.settings.Tabs, Tiles: a.settings.Tiles, Panel: a.settings.Panel}
	for id := range testThemes {
		installFixture(t, a.dir, id)
	}
	openThemes(s, 3)
	s.click("Theme Light")
	if a.settings.Theme != "light" || bright(white) || !bright(ground) || a.settings.Tiles != "large" || a.theme.font != "" {
		t.Fatalf("%q, text %v on %v, %s", a.settings.Theme, white, ground, a.settings.Tiles)
	}
	// Text on the button that removes has to be readable whatever its colour.
	if themes.Contrast(themes.Color(on(brick)), themes.Color(brick)) < 4.5 {
		t.Error("the danger button cannot be read")
	}
	s.click("Theme Lines")
	if a.settings.Panel != "hidden" || a.theme.font != "mono" || cornerCards != 0 || *a.settings.BeforeTheme != layout {
		t.Fatalf("%s, %s, %v, before %+v", a.settings.Panel, a.theme.font, cornerCards, a.settings.BeforeTheme)
	}
	if kept, err := a.dir.LoadSettings(); err != nil || kept.Theme != "lines" || *kept.BeforeTheme != layout {
		t.Error("it was not saved", err)
	}
	// What the user changes afterwards stays while it is read again.
	a.settings.Tiles = "huge"
	s.click("Instances")
	openThemes(s, 3)
	s.waitFor("the reading", func() bool { return a.look != nil })
	if a.settings.Tiles != "huge" {
		t.Error("the tiles are", a.settings.Tiles)
	}
	s.click("Theme Stones")
	s.waitFor("the picture", func() bool { return a.wall != nil && a.wallOf == "stones" })
	s.quiet()
	s.click("Look")
	if s.has("Background colour") || !s.has("Themes") {
		t.Error("the colours of the own look are offered with a theme")
	}
	openThemes(s, 3)
	s.click("Theme Tequila")
	s.frame()
	now := core.Layout{Design: a.settings.Design, Tabs: a.settings.Tabs, Tiles: a.settings.Tiles, Panel: a.settings.Panel}
	if a.settings.Theme != "" || a.settings.BeforeTheme != nil || now != layout || !same(palette(), own) || a.theme.font != "" {
		t.Errorf("%q, %+v, %v instead of %v", a.settings.Theme, now, palette(), own)
	}
}

func TestBrokenTheme(t *testing.T) {
	dir := core.Dir(t.TempDir())
	if err := core.WriteFile(filepath.Join(themes.Dir(dir), "bad", "theme.json"), []byte("{")); err != nil {
		t.Fatal(err)
	}
	if err := dir.SaveSettings(core.Settings{Theme: "bad", Tabs: "top"}); err != nil {
		t.Fatal(err)
	}
	a, err := newApp(dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.work.Wait)
	if a.look != nil || !a.toast.bad || a.settings.Theme != "bad" {
		t.Errorf("look %v, message %q", a.look, a.toast.text)
	}
	s := &screen{t: t, app: a, scale: 1, size: image.Pt(1180, 740)}
	s.waitFor("the library", func() bool { return a.library.loaded })
	if ground != rgb(0x110c17) {
		t.Error("not the own look:", ground)
	}
}

func TestImportTheme(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	file, err := themes.Export(testTheme(t, "light"), nil)
	if err != nil {
		t.Fatal(err)
	}
	a.pick = func(...string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(file)), nil }
	openThemes(s, 0)
	s.click("Import")
	s.waitFor("the theme", func() bool { return a.settings.Theme == "light" && len(a.gallery.installed) == 1 })
	if a.modal != nil {
		t.Fatal("asks although it is new")
	}
	// The same one again is replaced only after a question.
	s.click("Import")
	s.waitFor("the question", func() bool { return a.modal != nil })
	turn := a.lookTurn
	s.click("Replace")
	s.waitFor("the theme again", func() bool { return a.lookTurn > turn && !a.picking })

	out := filepath.Join(t.TempDir(), "out")
	a.saveAs = func(name string) (io.WriteCloser, error) {
		if name != "light.tequila-theme" {
			t.Error("the name is", name)
		}
		return os.Create(out)
	}
	s.rightClick("Theme Light")
	s.click("Share as a file")
	s.waitFor("the file", func() bool {
		data, _ := os.ReadFile(out)
		th, err := themes.Peek(data)
		return err == nil && th.ID == "light" && !a.picking
	})

	s.rightClick("Theme Light")
	s.click("Remove")
	if len(themes.List(a.dir)) != 1 {
		t.Fatal("removed without asking")
	}
	s.click("Remove")
	s.waitFor("it to go", func() bool { return len(a.gallery.installed) == 0 })
	if a.settings.Theme != "" || a.look != nil || len(themes.List(a.dir)) != 0 {
		t.Error("still in use:", a.settings.Theme)
	}
}

func TestThemeStore(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	offer := themes.Offer{Theme: testTheme(t, "light")}
	answer, failure, asked := []themes.Offer{offer}, error(nil), 0
	a.themeOffers = func(context.Context) ([]themes.Offer, error) { asked++; return answer, failure }
	a.getTheme = func(_ context.Context, d core.Dir, o themes.Offer) (themes.Theme, error) {
		return themes.Save(d, o.Theme, nil)
	}
	openThemes(s, 0)
	s.waitFor("the store", func() bool { return len(a.gallery.offers) == 1 })
	s.click("Theme Light")
	s.click("Install")
	s.waitFor("the theme", func() bool { return a.settings.Theme == "light" && len(a.gallery.installed) == 1 })

	// A later version is offered, and taken with one click. It is not asked for
	// again so soon.
	s.click("Instances")
	openThemes(s, 1)
	if asked != 1 {
		t.Fatal("asked", asked, "times")
	}
	a.gallery.offers[0].Version = 2
	s.click("Update Light")
	s.waitFor("the update", func() bool { return len(a.gallery.installed) == 1 && a.gallery.installed[0].Version == 2 })

	for _, c := range []struct {
		err    error
		failed bool
	}{{&web.StatusError{Code: http.StatusNotFound}, false}, {errors.New("no network"), true}} {
		answer, failure = nil, c.err
		a.gallery.offers, a.gallery.asked = nil, time.Time{}
		s.click("Instances")
		openThemes(s, 1)
		s.waitFor("the answer", func() bool { return a.gallery.loaded && !a.gallery.asking })
		if (a.gallery.failed != nil) != c.failed || s.has("Try again") != c.failed {
			t.Errorf("%v: failed with %v", c.err, a.gallery.failed)
		}
	}
	answer, failure = []themes.Offer{offer}, nil
	s.click("Try again")
	s.waitFor("the store", func() bool { return len(a.gallery.offers) == 1 })
}

func TestMakeTheme(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // so that no folder is opened
	s := newScreen(t, 1)
	a := s.app
	openThemes(s, 0)
	s.click("Make a theme")
	s.waitFor("the theme", func() bool { return len(a.gallery.installed) == 1 })
	s.click("Make a theme")
	s.waitFor("another", func() bool { return len(a.gallery.installed) == 2 })
	for _, id := range []string{"my-theme", "my-theme-2"} {
		if _, err := themes.Load(a.dir, id); err != nil {
			t.Error(id, err)
		}
	}
	// Whatever the user has chosen makes a theme that can be read.
	for _, plain := range []bool{false, true} {
		for _, shade := range shades {
			for _, c := range accents {
				lift(plain, shade.id)
				gold = c.color
				th := current()
				th.ID, th.Name = "x", "x"
				if _, err := themes.Export(th, nil); err != nil {
					t.Errorf("%s with %s: %v", shade.name, c.name, err)
				}
			}
		}
	}
}

func TestSquareButtons(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	for id := range testThemes {
		th := installFixture(t, a.dir, id)
		th.Corners.Controls, th.Corners.Cards = 0, 0
		a.wearTheme(&th)
		s.click("Settings")
		s.point("Look", pointer.Move)
		s.point("Themes", pointer.Press)
		s.point("Themes", pointer.Release)
		s.point("Make a theme", pointer.Move)
		s.point("Make a theme", pointer.Press)
		s.press(key.NameEscape)
		s.point("Instances", pointer.Press, pointer.Release)
	}
}

// TestSnapshotThemes saves pictures of the pages in themes: those of the folder
// in TEQUILA_THEMES, or else those of the tests.
func TestSnapshotThemes(t *testing.T) {
	out := os.Getenv("TEQUILA_SNAPSHOT")
	if out == "" {
		t.Skip("set TEQUILA_SNAPSHOT to a folder to save screenshots")
	}
	var ids []string
	from := os.Getenv("TEQUILA_THEMES")
	if from != "" {
		for _, e := range themes.List(core.Dir(filepath.Dir(from))) {
			ids = append(ids, e.ID)
		}
	} else {
		ids = []string{"light", "lines", "stones"}
	}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) { snapshotTheme(t, out, from, id) })
	}
}

func snapshotTheme(t *testing.T, out, from, id string) {
	s := newScreen(t, 1)
	a := s.app
	var th themes.Theme
	if from != "" {
		if err := os.CopyFS(themes.Dir(a.dir), os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
		var err error
		if th, err = themes.Load(a.dir, id); err != nil {
			t.Fatal(err)
		}
	} else {
		th = installFixture(t, a.dir, id)
	}
	// The store has an update of one that is installed, and one that is new.
	newer, other := th, testTheme(t, "light")
	newer.Version++
	other.ID, other.Name = "another", "Another one"
	a.themeOffers = func(context.Context) ([]themes.Offer, error) {
		return []themes.Offer{{Theme: newer}, {Theme: other}}, nil
	}
	s.seven()
	a.library.reload(a)
	s.waitFor("instances", func() bool { return len(a.library.items) == 7 })
	a.wearTheme(&th)
	settle := func() {
		s.waitFor("pictures", func() bool {
			return (a.slide.at == 0 || a.slide.at == 100) && !time.Now().Before(a.library.openAt) && a.worlds.loading == 0 && a.local.loading == 0 &&
				time.Since(a.backdrop.changed) > blend+300*time.Millisecond
		})
		time.Sleep(50 * time.Millisecond)
		s.frame()
	}
	for _, size := range []struct {
		name string
		size image.Point
	}{{"", image.Pt(1180, 740)}, {"-small", image.Pt(960, 620)}} {
		s.size = size.size
		if size.name != "" {
			a.settings.Tabs = "left"
		}
		snap := func(view string) {
			settle()
			s.save(out, "t-"+id+"-"+view+size.name)
		}
		layout := a.settings.Panel
		a.goTo(pageLibrary)
		a.settings.Panel = "right"
		s.click("Skyblock")
		s.waitFor("the panel", func() bool { return s.has("Duplicate") })
		s.point("Duplicate", pointer.Move)
		snap("library")
		s.rightClick("Better MC")
		snap("menu")
		s.press(key.NameEscape)
		s.press(key.NameDeleteForward)
		snap("dialog")
		s.press(key.NameEscape)
		s.click("Edit")
		s.waitFor("the form", func() bool { return a.page == pageForm })
		a.form.seed, a.form.scene = 1, 2
		a.form.before = a.form.state()
		snap("form")
		a.goTo(pageSkins)
		pick := testSkin(t)
		a.pick = func(...string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(pick)), nil }
		if a.skins.model == nil {
			s.click("Choose a file")
			s.waitFor("the skin", func() bool { return a.skins.model != nil })
		}
		snap("skins")
		a.settings.Panel = layout
		a.goTo(pageSettings)
		a.prefs.section.index = sectionLook
		snap("settings")
		a.prefs.section.index = sectionThemes
		s.waitFor("the themes", func() bool { return len(a.gallery.installed) > 0 && a.gallery.loaded })
		a.toast = toast{}
		snap("themes")
		a.prefs.list.Position.First, a.prefs.list.Position.Offset = 2, 0
		snap("themes-store")
		a.prefs.list.Position.First = 0
	}
}

// testSkin is a skin of patches, so that the body can be told apart.
func testSkin(t *testing.T) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			img.Set(x, y, color.NRGBA{R: uint8(x * 4), G: uint8(y * 4), B: 140, A: 255})
		}
	}
	draw.Draw(img, image.Rect(32, 0, 64, 16), image.Transparent, image.Point{}, draw.Src)
	return encoded(t, img)
}

// Every mix of colours in Look can be made into a theme, so each is readable.
func TestThemeFromAnyLook(t *testing.T) {
	a := newScreen(t, 1).app
	t.Cleanup(func() { a.settings.Accent, a.settings.Shade = "", ""; a.dress(nil) })
	for _, s := range shades {
		for _, c := range accents {
			a.settings.Accent, a.settings.Shade = c.id, s.id
			a.dress(nil)
			made := current()
			made.ID, made.Name = "my-theme", "My theme"
			if _, err := themes.Save(a.dir, made, nil); err != nil {
				t.Errorf("%s on %s: %v", c.name, s.name, err)
			}
		}
	}
}

// The menu of a theme also opens without the right mouse button.
func TestThemeMenuButton(t *testing.T) {
	s := newScreen(t, 1)
	installFixture(t, s.app.dir, "light")
	openThemes(s, 1)
	s.click("More for Light")
	s.frame()
	if !s.has("Share as a file") || !s.has("Remove") {
		t.Error("there is no menu")
	}
	if s.app.settings.Theme != "" {
		t.Error("the theme was put on as well")
	}
}
