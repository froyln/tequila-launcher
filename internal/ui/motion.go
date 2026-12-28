package ui

import (
	"image"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
)

// glide is a number that eases towards a target. It asks for frames only
// while it is moving, so nothing is drawn once it has arrived.
type glide struct {
	at    float32
	last  time.Time
	begun bool
}

// calm reports whether the user has turned animations off.
func calm(gtx layout.Context) bool {
	v, _ := gtx.Values["calm"].(bool)
	return v
}

// from starts a movement at a value of its own.
func (g *glide) from(at float32) { g.at, g.begun, g.last = at, true, time.Time{} }

// to moves a step closer to target and returns the new value. Speed is how
// quickly the distance shrinks. The first call jumps straight there.
func (g *glide) to(gtx layout.Context, target, speed float32) float32 {
	if !g.begun || calm(gtx) {
		g.at, g.begun = target, true
	}
	// After a pause the last frame may be long ago.
	dt := float32(min(max(gtx.Now.Sub(g.last), 0), time.Second/30).Seconds())
	g.last = gtx.Now
	if g.at == target {
		return target
	}
	g.at += (target - g.at) * (1 - float32(math.Exp(float64(-dt*speed))))
	if d := g.at - target; d < 0.3 && d > -0.3 {
		g.at = target
		return target
	}
	gtx.Execute(op.InvalidateCmd{})
	return g.at
}

// scaled draws a recorded widget at a slightly different size, around its
// middle. Its layout and the area that takes clicks stay the same.
func scaled(gtx layout.Context, size image.Point, by float32, call op.CallOp) {
	if by != 1 {
		mid := layout.FPt(size).Mul(0.5)
		defer op.Affine(f32.AffineId().Scale(mid, f32.Pt(by, by))).Push(gtx.Ops).Pop()
	}
	call.Add(gtx.Ops)
}

const burstTime = 360 * time.Millisecond

// burst throws a few pixels up from where the mouse was pressed, like a block
// being broken.
func burst(gtx layout.Context, presses []widget.Press) {
	if calm(gtx) {
		return
	}
	for _, p := range presses {
		age := gtx.Now.Sub(p.Start)
		if p.Cancelled || age < 0 || age >= burstTime {
			continue
		}
		t := float32(age) / float32(burstTime)
		unit := float32(gtx.Dp(1))
		m := op.Record(gtx.Ops)
		for i := range 9 {
			// Fixed directions look random enough and need no state.
			side := (float32(i*5%9) - 4) * 9
			up := 26 + float32(i*7%9)*4
			x := float32(p.Position.X) + side*t*unit
			y := float32(p.Position.Y) + (60*t*t-up*t)*unit
			w := float32(3+i%3) * (1 - t) * unit
			c := gold
			if i%3 == 0 {
				c = white
			}
			fill(gtx, c, image.Rect(int(x-w), int(y-w), int(x+w), int(y+w)))
		}
		op.Defer(gtx.Ops, m.Stop()) // above neighbouring widgets
		gtx.Execute(op.InvalidateCmd{})
	}
}
