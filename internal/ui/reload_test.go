package ui

import (
	"testing"

	"github.com/froyln/tequila-launcher/internal/core"
)

// TestReloadOrder has a list arrive that was read before the game started.
func TestReloadOrder(t *testing.T) {
	s := newScreen(t, 1)
	a, l := s.app, &s.app.library
	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 2048})
	if err != nil {
		t.Fatal(err)
	}
	l.reload(a)
	s.waitFor("the instance", func() bool { return l.instance(in.ID) != nil })
	l.reload(a)
	a.work.Wait() // it is read, and handed over with the next frame
	a.started(in, "0.18.5")
	s.frame()
	if it := l.instance(in.ID); it.LoaderVersion != "0.18.5" || it.Played.IsZero() {
		t.Errorf("went back to %+v", it.Instance)
	}
	a.work.Wait()
	s.frame()
	if it := l.instance(in.ID); it.LoaderVersion != "0.18.5" || it.Played.IsZero() {
		t.Errorf("read %+v", it.Instance)
	}
}
