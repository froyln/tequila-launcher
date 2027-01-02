package ui

import (
	"image"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/froyln/tequila-launcher/internal/core"
)

// TestDrag moves instances and groups with the mouse, and makes, renames and
// deletes groups from the menu of a right-click.
func TestDrag(t *testing.T) {
	s := newScreen(t, 1)
	a, l := s.app, &s.app.library
	for _, name := range []string{"A", "B", "C", "D"} {
		if _, err := a.dir.CreateInstance(core.Instance{Name: name, GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096}); err != nil {
			t.Fatal(err)
		}
	}
	l.reload(a)
	s.waitFor("the instances", func() bool { return s.has("D") })
	want := func(what, list string) {
		t.Helper()
		s.frame()
		var got []string
		for _, g := range append(slices.Clone(a.settings.Groups), "") {
			one := g + ":"
			for _, ln := range l.lines {
				for _, it := range ln.items {
					if it.Group == g {
						one += " " + it.Name
					}
				}
			}
			got = append(got, one)
		}
		if all := strings.Join(got, "/"); all != list {
			t.Fatalf("%s: %q, want %q", what, all, list)
		}
	}
	// spotOn is a place on something, from 0 to 1 across it.
	spotOn := func(label string, x float32) f32.Point {
		t.Helper()
		s.waitFor("the panel to rest", func() bool { return s.app.slide.at == 0 || s.app.slide.at == 100 })
		b := s.bounds(label)
		return f32.Pt(float32(b.Min.X)+x*float32(b.Dx()), float32(b.Min.Y+b.Max.Y)/2)
	}
	lift := func(label string, to f32.Point) {
		t.Helper()
		from := spotOn(label, 0.5)
		s.at(from, pointer.Move)
		s.at(from, pointer.Press)
		s.at(from.Add(f32.Pt(3, 20)), pointer.Move)
		s.at(to, pointer.Move)
	}
	drag := func(label string, to f32.Point) {
		t.Helper()
		lift(label, to)
		s.at(to, pointer.Release)
		s.frame()
	}
	out := os.Getenv("TEQUILA_SNAPSHOT")
	picture := func(name string) {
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

	// The order.
	drag("A", spotOn("C", 0.9))
	want("A after C", ": B C A D")
	if a.settings.Sort != "own" || l.selected != "" {
		t.Errorf("sorted by %q, selected %q", a.settings.Sort, l.selected)
	}
	drag("D", spotOn("B", 0.1))
	want("D first", ": D B C A")
	drag("D", spotOn("B", 0.1))
	want("D where it was", ": D B C A")
	drag("B", f32.Pt(300, 10))
	want("B dropped outside", ": D B C A")
	lift("B", spotOn("A", 0.9))
	s.press(key.NameEscape)
	s.at(spotOn("A", 0.9), pointer.Release)
	want("B after Escape", ": D B C A")

	// A group without instances, from a right-click on nothing.
	space := f32.Pt(300, 600)
	menu := func(at f32.Point) {
		s.button = pointer.ButtonSecondary
		s.at(at, pointer.Move)
		s.at(at, pointer.Press, pointer.Release)
		s.button = 0
	}
	menu(space)
	if !s.has("New group") || s.has("Delete group") {
		t.Fatal("no menu on a right-click beside the instances")
	}
	picture("drag-menu")
	s.click("New group")
	s.frame()
	s.write("Farm")
	s.press(key.NameReturn)
	want("an empty group", "Farm:/: D B C A")
	picture("drag-empty")
	menu(space)
	s.click("New group")
	s.frame()
	s.write("Mods")
	s.press(key.NameReturn)
	want("two empty groups", "Farm:/Mods:/: D B C A")

	// Into groups, out of them, and a place among others at once.
	drag("B", spotOn("Group Farm", 0.5))
	want("B into Farm", "Farm: B/Mods:/: D C A")
	lift("A", spotOn("B", 0.1))
	picture("drag-over")
	s.at(spotOn("B", 0.1), pointer.Release)
	s.frame()
	want("A before B", "Farm: A B/Mods:/: D C")
	drag("C", spotOn("Group Farm", 0.5))
	drag("D", spotOn("Group Farm", 0.5))
	s.frame()
	if s.has("Group Other instances") {
		t.Error("a heading for nothing")
	}
	lift("D", spotOn("A", 0.1)) // now there is a place for those without a group
	picture("drag-out")
	s.at(spotOn("Group Other instances", 0.5), pointer.Move)
	s.at(spotOn("Group Other instances", 0.5), pointer.Release)
	want("D out of Farm", "Farm: A B C/Mods:/: D")
	if saved, err := a.dir.ListInstances(); err != nil || saved[0].Group != "Farm" || saved[3].Group != "" {
		t.Errorf("saved %+v, %v", saved, err)
	}

	// Each group below the last, as in Prism, and back.
	menu(space)
	s.click("Groups below each other")
	heads := 0
	for _, ln := range l.lines {
		if ln.heading {
			heads++
		}
	}
	if heads != 3 || a.settings.GroupLayout != "below" {
		t.Errorf("%d lines with a heading, %q", heads, a.settings.GroupLayout)
	}
	picture("drag-below")
	drag("D", spotOn("Group Mods", 0.5))
	want("D into Mods", "Farm: A B C/Mods: D/:")
	lift("D", spotOn("Group Farm", 0.5))
	s.at(spotOn("Group Other instances", 0.5), pointer.Move)
	s.at(spotOn("Group Other instances", 0.5), pointer.Release)
	want("D out of Mods", "Farm: A B C/Mods:/: D")
	menu(space)
	s.click("Groups side by side")

	// Groups have an order, too, and keep it without their instances.
	drag("Group Mods", spotOn("Group Farm", 0.5))
	want("Mods first", "Mods:/Farm: A B C/: D")
	menu(spotOn("Group Farm", 0.5))
	picture("drag-group-menu")
	s.click("Rename group")
	s.frame()
	picture("drag-rename")
	s.router.Queue(key.EditEvent{Range: key.Range{End: 4}, Text: "Beans"}) // over the old name
	s.frame()
	s.press(key.NameReturn)
	want("a new name", "Mods:/Beans: A B C/: D")
	menu(spotOn("Group Beans", 0.5))
	s.click("New instance")
	if a.page != pageForm || a.form.group.Text() != "Beans" || a.unsaved() {
		t.Error("the form does not start in the group")
	}
	a.goTo(pageLibrary)
	s.waitFor("the page", func() bool { return a.enter.at == 0 && s.has("Group Beans") })
	menu(spotOn("Group Mods", 0.5))
	s.click("Delete group") // it is empty, so there is no question
	menu(spotOn("Group Beans", 0.5))
	s.click("Delete group")
	if a.modal == nil {
		t.Fatal("no question")
	}
	s.click("Delete group")
	want("no groups", ": D A B C")
	if saved, err := a.dir.LoadSettings(); err != nil || len(saved.Groups) != 0 || len(saved.Order) != 4 {
		t.Errorf("saved %q %q, %v", saved.Groups, saved.Order, err)
	}
	s.click("A")
	if l.selected == "" {
		t.Error("a click no longer selects")
	}
}

// TestDragFar carries the first instance to the last place of a long list,
// which scrolls by itself, and back.
func TestDragFar(t *testing.T) {
	s := newScreen(t, 1)
	a, l := s.app, &s.app.library
	a.settings.Design, a.settings.Tiles = "worlds", "large"
	a.settings.Groups = []string{"Empty"}
	for i := range 40 {
		if _, err := a.dir.CreateInstance(core.Instance{Name: "I" + strconv.Itoa(100+i), GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096}); err != nil {
			t.Fatal(err)
		}
	}
	l.reload(a)
	s.waitFor("the instances", func() bool { return s.has("I100") })
	carry := func(from string, y float32, until string, side float32) {
		t.Helper()
		b := s.bounds(from)
		at := f32.Pt(float32(b.Min.X+b.Max.X)/2, float32(b.Min.Y+b.Max.Y)/2)
		s.at(at, pointer.Move)
		s.at(at, pointer.Press)
		s.at(f32.Pt(at.X, y), pointer.Move)
		old := image.Pt(-1, 0)
		s.waitFor("the end of the list", func() bool {
			p := image.Pt(l.list.Position.First, l.list.Position.Offset)
			still := p == old
			old = p
			return still && s.has(until)
		})
		if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
			s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
			s.save(out, "drag-far-"+until)
		}
		b = s.bounds(until)
		to := f32.Pt(float32(b.Min.X)+side*float32(b.Dx()), float32(b.Min.Y+b.Max.Y)/2)
		s.at(to, pointer.Move)
		s.at(to, pointer.Release)
		s.frame()
	}
	carry("I100", float32(s.size.Y-8), "I139", 0.9)
	if list := l.sorted(a); list[39].Name != "I100" || list[38].Name != "I139" || list[0].Name != "I101" {
		t.Fatalf("the last are %s and %s", list[38].Name, list[39].Name)
	}
	carry("I100", 130, "I101", 0.1)
	if list := l.sorted(a); list[0].Name != "I100" || list[39].Name != "I139" {
		t.Fatalf("the first is %s", list[0].Name)
	}
	s.quiet()
}
