package ui

import (
	"image"
	"os"
	"strconv"
	"testing"

	"gioui.org/io/key"

	"github.com/froyln/tequila-launcher/internal/core"
)

// TestChangeGroup makes groups and moves instances between them from the menu
// of a right-click.
func TestChangeGroup(t *testing.T) {
	s := newScreen(t, 1)
	a, l := s.app, &s.app.library
	for _, name := range []string{"Beans", "Corn"} {
		if _, err := a.dir.CreateInstance(core.Instance{Name: name, GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096}); err != nil {
			t.Fatal(err)
		}
	}
	l.reload(a)
	s.waitFor("the instances", func() bool { return s.has("Beans") && s.has("Corn") })
	group := func(name string) string {
		t.Helper()
		saved, err := a.dir.ListInstances()
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range saved {
			if in.Name == name {
				return in.Group
			}
		}
		t.Fatalf("%s is gone", name)
		return ""
	}
	picture := func(name string) {
		out := os.Getenv("TEQUILA_SNAPSHOT")
		if out == "" {
			return
		}
		was := s.size
		for _, size := range []image.Point{was, image.Pt(960, 620)} {
			s.size = size
			s.frame()
			s.waitFor("pictures", func() bool { return a.worlds.loading == 0 && (a.slide.at == 0 || a.slide.at == 100) })
			s.save(out, name+"-"+strconv.Itoa(size.X))
		}
		s.size = was
		s.frame()
	}

	s.rightClick("Beans")
	picture("group-action")
	s.click("Change group") // there are none yet, so it asks for a name at once
	s.frame()
	s.press(key.NameReturn)
	if a.modal == nil {
		t.Fatal("made a group without a name")
	}
	s.write("  Farm ")
	picture("group-new")
	s.press(key.NameReturn)
	s.waitFor("the group", func() bool { return s.has("Group Farm") })
	if g := group("Beans"); g != "Farm" || a.modal != nil {
		t.Fatalf("Beans is in %q", g)
	}

	a.settings.Collapsed = []string{"Farm"}
	s.rightClick("Corn")
	s.click("Change group")
	picture("group-menu")
	s.click("Farm")
	if g := group("Corn"); g != "Farm" || len(a.settings.Collapsed) != 0 {
		t.Errorf("Corn is in %q, closed %q", g, a.settings.Collapsed)
	}
	s.frame()

	s.rightClick("Corn")
	s.click("Change group")
	s.click("New group")
	s.frame()
	s.write("farm") // the one that exists
	s.click("Create group")
	if g := group("Corn"); g != "Farm" {
		t.Errorf("a second group %q", g)
	}

	s.rightClick("Corn")
	s.click("Change group")
	s.click("No group")
	if g := group("Corn"); g != "" {
		t.Errorf("Corn is still in %q", g)
	}
}
