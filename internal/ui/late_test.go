package ui

import (
	"path/filepath"
	"testing"

	"github.com/froyln/tequila-launcher/internal/core"
)

func makeInstances(t *testing.T, s *screen, names ...string) (ids []string) {
	t.Helper()
	for _, n := range names {
		in, err := s.app.dir.CreateInstance(core.Instance{Name: n, GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 2048})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, in.ID)
	}
	s.app.library.reload(s.app)
	s.waitFor("the instances", func() bool { return len(s.app.library.items) == len(names) })
	return ids
}

// TestLateRead hands over what was read before a change after what was read
// later. It must not bring back what is gone.
func TestLateRead(t *testing.T) {
	s := newScreen(t, 1)
	a, c := s.app, &s.app.contents
	id := makeInstances(t, s, "Beans")[0]
	jar := filepath.Join(a.dir.GameDir(id), "mods", "old.jar")
	if err := core.WriteFile(jar, []byte("x")); err != nil {
		t.Fatal(err)
	}
	a.openContents(a.library.items[0])
	s.waitFor("the mods", func() bool { return len(c.items) == 1 })
	a.work.Wait()
	s.frame()

	c.reload(a)
	a.work.Wait()
	a.mu.Lock()
	late := a.queue
	a.queue = nil
	a.mu.Unlock()
	if err := a.dir.TrashFile(jar); err != nil {
		t.Fatal(err)
	}
	c.reload(a)
	a.work.Wait()
	s.frame()
	for _, f := range late {
		f()
	}
	if len(c.items) != 0 {
		t.Errorf("%v is back", c.items)
	}
}
