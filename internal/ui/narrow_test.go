package ui

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"testing"
)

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
