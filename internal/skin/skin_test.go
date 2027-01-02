package skin

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"testing"
)

var (
	red   = color.NRGBA{200, 0, 0, 255}
	green = color.NRGBA{0, 200, 0, 255}
	blue  = color.NRGBA{0, 0, 200, 255}
)

func encode(t testing.TB, img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// painted has a green face, a blue back of the head and is red elsewhere.
func painted(h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 64, h))
	paint := func(r image.Rectangle, c color.NRGBA) {
		draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
	}
	paint(image.Rect(0, 0, 32, 32), red)
	paint(image.Rect(32, 16, 56, 32), red)
	if h == 64 {
		paint(image.Rect(16, 48, 48, 64), red)
	}
	paint(image.Rect(8, 8, 16, 16), green)
	paint(image.Rect(24, 8, 32, 16), blue)
	return img
}

func TestDecode(t *testing.T) {
	for _, h := range []int{32, 64} {
		s, err := Decode(encode(t, painted(h)))
		if err != nil || s.Slim {
			t.Fatalf("height %d: %+v, %v", h, s, err)
		}
		if s.tex.NRGBAAt(20, 56) != red {
			t.Errorf("height %d: the left leg is missing", h)
		}
	}
	hat := painted(32)
	draw.Draw(hat, image.Rect(32, 0, 64, 16), image.Black, image.Point{}, draw.Src)
	if s, err := Decode(encode(t, hat)); err != nil || s.tex.NRGBAAt(40, 10).A != 0 {
		t.Errorf("a solid hat was kept: %v", err)
	}
	slim := painted(64)
	draw.Draw(slim, image.Rect(54, 20, 56, 32), image.Transparent, image.Point{}, draw.Src)
	if s, err := Decode(encode(t, slim)); err != nil || !s.Slim {
		t.Errorf("slim arms not noticed: %v", err)
	}
	if _, err := Decode(encode(t, image.NewNRGBA(image.Rect(0, 0, 65, 64)))); err == nil {
		t.Error("accepted a picture of the wrong size")
	}
	if _, err := Decode([]byte("no")); err == nil {
		t.Error("accepted something that is not a picture")
	}
}

func TestRender(t *testing.T) {
	s, err := Decode(encode(t, painted(64)))
	if err != nil {
		t.Fatal(err)
	}
	// The middle of the head, seen from the front and from behind.
	const w, h = 100, 190
	if c := s.Render(0, w, h, true).RGBAAt(w/2, 38); c.G == 0 || c.A != 255 {
		t.Errorf("the face is %v", c)
	}
	if c := s.Render(3.14159, w, h, false).RGBAAt(w/2, 38); c.B == 0 || c.A != 255 {
		t.Errorf("the back of the head is %v", c)
	}
	if c := s.Render(0, w, h, true).RGBAAt(2, 2); c.A != 0 {
		t.Errorf("the background is %v", c)
	}
}

func BenchmarkRender(b *testing.B) {
	s, err := Decode(encode(b, painted(64)))
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		s.Render(0.5, 240, 440, false)
	}
}

func TestCape(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	red, blue := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 255}
	draw.Draw(img, image.Rect(1, 1, 6, 17), image.NewUniform(red), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(6, 1, 11, 17), image.NewUniform(blue), image.Point{}, draw.Src)
	c, err := DecodeCape(encode(t, img))
	if err != nil {
		t.Fatal(err)
	}
	if p := c.Picture(3); p.Rect.Dx() != 30 || p.NRGBAAt(0, 0) != red || p.NRGBAAt(29, 47) != blue {
		t.Error("the picture does not show the outer side")
	}
	s := Blank()
	s.Cape = c
	const w, h = 100, 180
	back := s.Render(math.Pi, w, h, false)
	// Seen from behind, the left half of the texture is on the left.
	if l, r := back.RGBAAt(w/2-8, h/2), back.RGBAAt(w/2+8, h/2); l.R < 200 || l.B != 0 || r.B < 200 || r.R != 0 {
		t.Errorf("from behind the cape is %v and %v", l, r)
	}
	if f := s.Render(0, w, h, false).RGBAAt(w/2, h/2); f.R == 0 || f.B == 0 {
		t.Errorf("the cape covers the front: %v", f)
	}
	if _, err := DecodeCape(encode(t, image.NewNRGBA(image.Rect(0, 0, 64, 64)))); err == nil {
		t.Error("accepted a skin as a cape")
	}
}

func TestElytra(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 128, 64)) // with more pixels than usual
	red, blue := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 255}
	draw.Draw(img, image.Rect(2, 2, 22, 34), image.NewUniform(red), image.Point{}, draw.Src)
	plain, err := DecodeCape(encode(t, img))
	if err != nil {
		t.Fatal(err)
	}
	if plain.HasElytra() {
		t.Error("found an elytra where there is none")
	}
	// The side that others see: blue where the wings meet, red further out.
	draw.Draw(img, image.Rect(72, 4, 82, 44), image.NewUniform(red), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(82, 4, 92, 44), image.NewUniform(blue), image.Point{}, draw.Src)
	c, err := DecodeCape(encode(t, img))
	if err != nil {
		t.Fatal(err)
	}
	if !c.HasElytra() {
		t.Fatal("the elytra was not found")
	}
	s := Blank()
	s.Cape, s.Elytra = c, true
	const w, h = 360, 360
	back := s.Render(math.Pi, w, h, false)
	wide := 0
	for x := range w / 2 {
		l, r := back.RGBAAt(x, h*6/10), back.RGBAAt(w-1-x, h*6/10)
		if l != r {
			t.Fatalf("the wings differ %d pixels from the edge: %v and %v", x, l, r)
		}
		if l.A != 0 && wide == 0 {
			wide = w/2 - x
			if l.R < 200 || l.B != 0 {
				t.Errorf("the outer edge is %v", l)
			}
		}
	}
	if c := back.RGBAAt(w/2-8, h*6/10); c.B < 200 || c.R != 0 {
		t.Errorf("where the wings meet it is %v", c)
	}
	if arms := 8 * h / 38; wide <= arms {
		t.Errorf("the wings reach %d pixels to the side, which is not beyond the arms with %d", wide, arms)
	}
	// In a narrow picture they fit as well.
	for yaw := 0.0; yaw < 2*math.Pi; yaw += 0.2 {
		img := s.Render(yaw, 130, 220, false)
		for y := range 220 {
			if img.RGBAAt(0, y).A != 0 || img.RGBAAt(129, y).A != 0 {
				t.Fatalf("turned by %.1f the wings are cut off", yaw)
			}
		}
	}
	if f := s.Render(0, w, h, false).RGBAAt(w/2, h/2); f.R == 0 || f.B == 0 {
		t.Errorf("the wings cover the front: %v", f)
	}
}
