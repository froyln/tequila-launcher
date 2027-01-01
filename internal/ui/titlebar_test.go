package ui

import (
	"os"
	"testing"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
)

// TestTitleBar presses what the system does not draw.
func TestTitleBar(t *testing.T) {
	s := newScreen(t, 1)
	var done []system.Action
	b := &s.app.title
	b.wanted, b.do = true, func(a system.Action) { done = append(done, a) }
	for i, label := range []string{"Minimize", "Maximize", "Restore", "Close"} {
		b.mode = app.Windowed
		if label == "Restore" {
			b.mode = app.Maximized
		}
		s.point(label, pointer.Press, pointer.Release)
		want := []system.Action{system.ActionMinimize, system.ActionMaximize, system.ActionUnmaximize, system.ActionClose}[i]
		if len(done) != i+1 || done[i] != want {
			t.Fatalf("%s did %v", label, done)
		}
	}
	b.mode = app.Windowed
	s.frame()
	if a, ok := s.router.ActionAt(f32.Pt(300, 18)); !ok || a != system.ActionMove {
		t.Error("the bar does not move the window")
	}
	if _, ok := s.router.ActionAt(f32.Pt(float32(s.size.X-22), 18)); ok {
		t.Error("the system takes the clicks on a button")
	}
	if s.app.size.Y != s.size.Y-36 {
		t.Error("the page has the wrong height:", s.app.size)
	}
	if dir := os.Getenv("TEQUILA_SNAPSHOT"); dir != "" {
		s.save(dir, "title-bar")
	}
}
