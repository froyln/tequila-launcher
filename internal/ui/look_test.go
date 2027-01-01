package ui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/mojang"
	"github.com/froyln/tequila-launcher/internal/skin"
)

func TestShades(t *testing.T) {
	defer lift(false, "")
	s := newScreen(t, 1)
	s.click("Settings")
	s.click("Ocean")
	if s.app.settings.Shade != "ocean" || ground.B <= ground.R {
		t.Fatalf("the shade is %q and the window %v", s.app.settings.Shade, ground)
	}
	if kept, err := s.app.dir.LoadSettings(); err != nil || kept.Shade != "ocean" {
		t.Error("the shade was not saved", err)
	}
	for _, c := range shades {
		s.app.settings.Shade = c.id
		s.frame()
		// Surfaces have to stay apart from each other, and text readable on them.
		for i, pair := range [][2]color.NRGBA{{ground, obsidian}, {obsidian, pebble}, {pebble, stone}, {stone, mist}} {
			if int(pair[1].G)-int(pair[0].G) < 8 {
				t.Errorf("%s: surfaces %d are %v and %v", c.name, i, pair[0], pair[1])
			}
		}
		if c.id == "pink" {
			s.app.settings.Accent = "pink" // the two together
		}
		s.snap("shade-" + c.name)
	}
	s.click("Violet")
	if ground != rgb(0x110c17) || mist != rgb(0xb4adc2) {
		t.Error("the first shade does not bring the usual colours back")
	}
}

func encoded(t *testing.T, img image.Image) []byte {
	t.Helper()
	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

func TestHead(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	s.waitFor("the first answer", func() bool { return a.heads["player"] != nil })
	tex := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(tex, tex.Rect, image.NewUniform(color.NRGBA{R: 200, G: 120, B: 80, A: 255}), image.Point{}, draw.Src)
	draw.Draw(tex, image.Rect(32, 0, 64, 16), image.Transparent, image.Point{}, draw.Src)             // no hat
	draw.Draw(tex, image.Rect(40, 8, 48, 10), image.NewUniform(color.Black), image.Point{}, draw.Src) // but hair
	tex.Set(10, 12, color.White)
	tex.Set(13, 12, color.White)
	asked := 0
	a.fetchWorn = func(_ context.Context, name string) (mojang.Worn, error) {
		asked++
		return mojang.Worn{Skin: encoded(t, tex)}, nil
	}
	s.frame()
	if asked != 0 {
		t.Error("asked again right after it failed")
	}
	a.heads["player"].asked = time.Now().Add(-time.Hour)
	s.frame()
	s.waitFor("the head", func() bool { return a.heads["player"].ready })
	s.frame()
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	m, err := skin.Decode(encoded(t, tex))
	if err != nil {
		t.Fatal(err)
	}
	if h := m.Head(); h.NRGBAAt(0, 0) != (color.NRGBA{A: 255}) || h.NRGBAAt(2, 4).G != 255 || h.NRGBAAt(0, 7).R != 200 {
		t.Error("the head lacks its hair, eyes or skin")
	}
	s.click("Account of Player")
	s.click("Manage accounts")
	s.snap("head")
}
