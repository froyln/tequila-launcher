package ui

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPictureRetry(t *testing.T) {
	s := newScreen(t, 1)
	c, loads := &s.app.web, 0
	get := func() *picture {
		p := c.get("x", false, func() (image.Image, error) {
			if loads++; loads == 1 {
				return nil, errors.New("no network")
			}
			return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
		})
		s.app.work.Wait()
		s.frame()
		return p
	}
	get()
	c.forget(false) // still on screen
	if get(); loads != 1 || !c.bad("x") {
		t.Fatalf("asked %d times in a row", loads)
	}
	s.frame()
	s.frame()
	c.forget(false)
	get()
	if get() == nil || loads != 2 {
		t.Errorf("no picture after %d tries", loads)
	}
}

// TestShotKept takes the small picture of a screenshot from the disk, but not
// after the screenshot has changed.
func TestShotKept(t *testing.T) {
	s := newScreen(t, 1)
	path := filepath.Join(t.TempDir(), "a.png")
	red, blue := color.NRGBA{R: 255, A: 255}, color.NRGBA{B: 255, A: 255}
	write := func(c color.Color, at time.Time) {
		img := image.NewNRGBA(image.Rect(0, 0, 1920, 1080))
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(png.Encode(f, img), f.Close(), os.Chtimes(path, at, at)); err != nil {
			t.Fatal(err)
		}
	}
	files := func() []string {
		list, _ := filepath.Glob(filepath.Join(s.app.dir.Cache(), "shots", "*.jpg"))
		return list
	}
	show := func() {
		t.Helper()
		s.app.local = pictures{app: s.app, workers: 2, budget: 20 << 20} // as after a new start
		s.waitFor("the screenshot", func() bool { return s.app.shot(path, tileSide) != nil })
	}
	at := time.Now().Add(-time.Hour)
	write(red, at)
	show()
	if len(files()) != 1 {
		t.Fatalf("stored %v", files())
	}
	first := files()[0]
	img, err := kept(first, func() (image.Image, error) { return nil, errors.New("not stored") })
	if err != nil {
		t.Fatal(err)
	}
	if r, _, b, _ := img.At(100, 100).RGBA(); img.Bounds().Dx() != tileSide || r < 0xf000 || b > 0x1000 {
		t.Errorf("stored %v with colour %v", img.Bounds(), img.At(100, 100))
	}
	if show(); len(files()) != 1 {
		t.Errorf("stored again: %v", files())
	}
	write(blue, at.Add(time.Minute))
	if show(); len(files()) != 2 {
		t.Errorf("an old picture was used: %v", files())
	}
}
