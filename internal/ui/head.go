package ui

import (
	"context"
	"image"
	"image/color"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/froyln/tequila-launcher/internal/skin"
)

// head is the face of an account's skin.
type head struct {
	img   paint.ImageOp
	ready bool
	asked time.Time
}

const headAgain = 5 * time.Minute // after which a failed one is asked for again

// setHead keeps the face of a skin. Its pixels stay sharp when they are enlarged.
func (a *App) setHead(id string, s *skin.Skin) {
	img := paint.NewImageOp(s.Head())
	img.Filter = paint.FilterNearest
	a.heads[id] = &head{img: img, ready: true}
}

// head draws the face of an account's skin, or a plain figure until it is known.
func (a *App) head(id, name string, size unit.Dp, fg color.NRGBA) layout.Widget {
	h := a.heads[id]
	if id != "" && (h == nil || !h.ready && time.Since(h.asked) > headAgain) {
		h = &head{asked: time.Now()}
		a.heads[id] = h
		fetch := a.fetchWorn
		a.async(func() func() {
			w, err := fetch(context.Background(), name)
			if err != nil {
				return nil // the figure stays
			}
			s, err := skin.Decode(w.Skin)
			if err != nil {
				return nil
			}
			return func() {
				if !a.heads[id].ready { // the skins page may have been faster
					a.setHead(id, s)
				}
			}
		})
	}
	if h == nil || !h.ready {
		return iconPlayer.layout(size, fg)
	}
	return func(gtx layout.Context) layout.Dimensions {
		// A whole number of pixels for each of the eight, or some would be wider.
		k := max((gtx.Dp(size)+7)/8, 1)
		side := image.Pt(8*k, 8*k)
		defer clip.Rect{Max: side}.Push(gtx.Ops).Pop()
		defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(float32(k), float32(k)))).Push(gtx.Ops).Pop()
		h.img.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		return layout.Dimensions{Size: side}
	}
}
