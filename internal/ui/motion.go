package ui

import (
	"image"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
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

// again asks for the next frame of an animation. Screens of 60 Hz draw as often
// as they can. Faster ones skip some frames, or a fade would take several times
// the work without looking better.
func again(gtx layout.Context) {
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(12 * time.Millisecond)})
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
	again(gtx)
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

const rippleTime = 380 * time.Millisecond

// ripple spreads a soft light from where the mouse was pressed.
func ripple(gtx layout.Context, size image.Point, presses []widget.Press) {
	if calm(gtx) {
		return
	}
	for _, p := range presses {
		age := gtx.Now.Sub(p.Start)
		if p.Cancelled || age < 0 || age >= rippleTime {
			continue
		}
		t := float32(age) / float32(rippleTime)
		r := int(float32(size.X+size.Y) * (1 - (1-t)*(1-t)))
		area := rounded(gtx, image.Rectangle{Max: size}).Push(gtx.Ops)
		at := image.Rectangle{Min: p.Position, Max: p.Position}.Inset(-r)
		paint.FillShape(gtx.Ops, alpha(white, uint8(22*(1-t))), clip.Ellipse(at).Op(gtx.Ops))
		area.Pop()
		again(gtx)
	}
}
