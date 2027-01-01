package ui

import (
	"bytes"
	"image"

	"github.com/froyln/tequila-launcher/internal/soft"
)

// Without a graphics card the window has to look the same. Edges and pictures
// that change size may differ a little.
func init() {
	painters := map[*screen]*soft.Painter{}
	kept := map[*screen]*image.RGBA{}
	compare = func(s *screen, name string, want *image.RGBA) {
		s.t.Helper()
		if painters[s] == nil {
			painters[s] = new(soft.Painter)
			s.t.Cleanup(func() { delete(painters, s); delete(kept, s) })
		}
		onto := func(p *soft.Painter, img *image.RGBA) {
			areas := p.Frame(&s.ops, img.Rect.Size())
			p.Paint(&soft.Canvas{Pix: img.Pix, Stride: img.Stride, Rect: img.Rect}, areas)
		}
		got := image.NewRGBA(want.Rect)
		onto(new(soft.Painter), got)
		off := 0
		for i, v := range want.Pix {
			if d := int(v) - int(got.Pix[i]); d > 32 || d < -32 {
				off++
			}
		}
		if off > len(want.Pix)/1000 {
			s.t.Errorf("%s: %d of %d values are not as on the graphics card", name, off, len(want.Pix))
		}
		// What only draws the changes has to end up the same.
		if kept[s] == nil || kept[s].Rect != want.Rect {
			kept[s] = image.NewRGBA(want.Rect)
		}
		onto(painters[s], kept[s])
		if !bytes.Equal(kept[s].Pix, got.Pix) {
			s.t.Errorf("%s: looks different if only the changes are drawn", name)
		}
	}
}
