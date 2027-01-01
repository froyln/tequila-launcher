package ui

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"testing"

	"github.com/froyln/tequila-launcher/internal/core"
)

// bounds gives where something with a label was drawn.
func (s *screen) bounds(label string) image.Rectangle {
	s.t.Helper()
	s.frame()
	for _, n := range s.router.AppendSemantics(nil) {
		if n.Desc.Label == label {
			return n.Desc.Bounds
		}
	}
	s.t.Fatalf("nothing is labelled %q", label)
	return image.Rectangle{}
}

func TestMinimalIsDefault(t *testing.T) {
	s := newScreen(t, 1)
	if s.app.settings.Design != "minimal" || !s.app.minimal() {
		t.Fatalf("design %q", s.app.settings.Design)
	}
}

// TestNarrowRow checks that a wide control goes below its text rather than
// crushing it.
func TestNarrowRow(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Vanilla, MemoryMB: 4096}); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	a.settings.Tabs, a.settings.Panel, s.size = "left", "right", image.Pt(949, 606)
	s.click("Beans")
	s.click("Settings")
	a.prefs.section.index = sectionPanel
	name := s.bounds("An instance with a picture of its own always shows that one.")
	control := s.bounds("Its world")
	if name.Dx() < 200 || control.Min.Y <= name.Min.Y || control.Min.X > name.Min.X+50 { // text bounds have no useful bottom
		t.Errorf("the text is at %v and its buttons at %v", name, control)
	}
}

// TestOwnPicture checks that the chosen picture is shown, and can be chosen
// again after a world.
func TestOwnPicture(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewNRGBA(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	a.pick = func(...string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(file.Bytes())), nil }
	s.click("Make an instance")
	if s.has("Your picture") {
		t.Fatal("a picture is offered before one was chosen")
	}
	s.click("Picture or GIF")
	s.waitFor("the picture", func() bool { return a.form.picture != "" })
	mine := a.form.picture
	s.click("Frozen night")
	if a.form.picture != "" {
		t.Fatal("the world was not chosen")
	}
	s.click("Your picture")
	if a.form.picture != mine {
		t.Fatalf("picture %q, want %q", a.form.picture, mine)
	}
}
