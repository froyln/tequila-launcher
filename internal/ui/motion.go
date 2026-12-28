package ui

import (
	"math"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
)

// glide is a number that eases towards a target. It asks for frames only
// while it is moving, so nothing is drawn once it has arrived.
type glide struct {
	at    float32
	last  time.Time
	begun bool
}

// to moves a step closer to target and returns the new value. Speed is how
// quickly the distance shrinks. The first call jumps straight there.
func (g *glide) to(gtx layout.Context, target, speed float32) float32 {
	if !g.begun {
		g.at, g.begun = target, true
	}
	// After a pause the last frame may be long ago.
	dt := min(float32(gtx.Now.Sub(g.last).Seconds()), 1.0/30)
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
