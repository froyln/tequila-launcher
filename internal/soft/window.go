//go:build linux || windows

package soft

import (
	"image"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/op"
)

// Window shows what a Painter draws.
type Window struct {
	mu      sync.Mutex
	painter Painter
	on      surface // nil before the window opens and after it closes
}

// surface is a window of the system.
type surface interface {
	// begin comes before a frame. It returns the areas that the system has lost.
	begin() []image.Rectangle
	// show has p draw the areas. perDp is how many pixels a unit of Gio has.
	show(p *Painter, areas []image.Rectangle, size image.Point, perDp float32) error
	// end comes after a frame, also if nothing changed.
	end()
	// rest frees what can be made again.
	rest()
	close()
}

// Attach begins to draw in the window of e.
func (w *Window) Attach(e app.ViewEvent) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.on = nil // if the window is gone, so is all of the system that belonged to it
	if !e.Valid() {
		return nil
	}
	on, err := open(e)
	if err != nil {
		return err
	}
	w.on = on
	return nil
}

// Close ends drawing. It has to come before the window closes, as Gio only
// tells of that when the connection to the system is gone.
func (w *Window) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.on != nil {
		w.on.close()
		w.on = nil
	}
}

// Rest frees what a window that stays as it is does not need.
func (w *Window) Rest() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.on != nil {
		w.on.rest()
		w.painter.Forget()
	}
}

// Frame draws operations and shows them. perDp is how many pixels a unit of
// Gio has.
func (w *Window) Frame(o *op.Ops, size image.Point, perDp float32) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.on == nil || size.X <= 0 || size.Y <= 0 {
		return nil
	}
	lost := w.on.begin()
	areas := w.painter.Frame(o, size)
	for _, r := range lost {
		if r = r.Intersect(image.Rectangle{Max: size}); !r.Empty() {
			areas = join(areas, r)
		}
	}
	if len(areas) > 0 {
		if err := w.on.show(&w.painter, areas, size, perDp); err != nil {
			return err
		}
	}
	w.on.end()
	return nil
}

// pace keeps frames from being drawn faster than the screen shows them, where
// the system does not.
type pace struct{ next time.Time }

// wait returns when a frame after this one is worth drawing. The first frame
// after a while does not wait.
func (p *pace) wait(rate float64) {
	if rate < 30 || rate > 1000 {
		rate = 60
	}
	p.next = p.next.Add(time.Duration(float64(time.Second) / rate))
	if left := time.Until(p.next); left > 0 {
		time.Sleep(left)
	} else {
		p.next = time.Now()
	}
}
