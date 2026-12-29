package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrash(t *testing.T) {
	d := Dir(t.TempDir())
	in, err := d.CreateInstance(Instance{Name: "Beans", GameVersion: "1.21.1", Loader: Fabric, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	game := d.GameDir(in.ID)
	put := func(name, text string) string {
		t.Helper()
		if err := WriteFile(name, []byte(text)); err != nil {
			t.Fatal(err)
		}
		return name
	}
	trash := func(name string) {
		t.Helper()
		if err := d.TrashFile(name); err != nil {
			t.Fatal(err)
		}
	}
	find := func(name string) Trashed {
		t.Helper()
		list, err := d.ListTrash()
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range list {
			if it.Name() == name {
				return it
			}
		}
		t.Fatalf("no %s in %+v", name, list)
		return Trashed{}
	}
	content := func(name, want string) {
		t.Helper()
		if data, err := os.ReadFile(name); err != nil || string(data) != want {
			t.Errorf("%s: %q, %v", name, data, err)
		}
	}
	refused := func(it Trashed, why string) {
		t.Helper()
		if err := d.Restore(it); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: got %v, want %s", it.Name(), err, why)
		}
	}

	shot := put(filepath.Join(game, "screenshots", "a.png"), "old")
	mod := put(filepath.Join(game, "mods", "sodium.jar"), "old")
	pack := put(filepath.Join(game, "saves", "World", "datapacks", "more.zip"), "old")
	skin := put(filepath.Join(d.Skins(), "cat.png"), "old")
	for _, name := range []string{shot, mod, pack, skin} {
		trash(name)
	}
	if id, inside := find("sodium.jar").Owner(); id != in.ID || inside != "mods/sodium.jar" {
		t.Errorf("belongs to %q as %q", id, inside)
	}

	// A picture gets another name if its own is taken, and a mod does not.
	put(shot, "new")
	put(mod, "new")
	if err := d.Restore(find("a.png")); err != nil {
		t.Fatal(err)
	}
	content(shot, "new")
	content(filepath.Join(game, "screenshots", "a-2.png"), "old")
	refused(find("sodium.jar"), "another sodium.jar")
	if err := os.Remove(mod); err != nil {
		t.Fatal(err)
	}
	if err := d.Restore(find("sodium.jar")); err != nil {
		t.Fatal(err)
	}
	content(mod, "old")
	if err := os.RemoveAll(filepath.Join(game, "saves", "World")); err != nil {
		t.Fatal(err)
	}
	refused(find("more.zip"), "world")

	// Whole instances, also next to a new one with the same name.
	if _, err := d.DeleteInstance(in.ID); err != nil {
		t.Fatal(err)
	}
	refused(find("more.zip"), "instance")
	again, err := d.CreateInstance(Instance{Name: "Beans", GameVersion: "1.8.9", Loader: Vanilla, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	old := find("beans")
	if old.Instance == nil || old.Instance.GameVersion != "1.21.1" || old.Bytes < 6 || old.Deleted.IsZero() {
		t.Errorf("got %+v", old)
	}
	if err := d.Restore(old); err != nil {
		t.Fatal(err)
	}
	content(filepath.Join(d.GameDir("beans-2"), "mods", "sodium.jar"), "old")
	if list, err := d.ListInstances(); err != nil || len(list) != 2 {
		t.Errorf("got %+v, %v", list, err)
	}

	// What earlier versions put there.
	if err := os.Rename(d.InstanceDir(again.ID), filepath.Join(d.Trash(), "beans-20261228-101112.000001")); err != nil {
		t.Fatal(err)
	}
	put(filepath.Join(d.Trash(), "dog-20261228-101112.000002.png"), "old")
	refused(find("dog-20261228-101112.000002.png"), "not known")
	if it := find("beans"); it.Deleted.Year() != 2026 || d.Restore(it) != nil {
		t.Errorf("could not restore %+v", it)
	}

	// Deleting for good, also what was interrupted.
	keep := put(filepath.Join(t.TempDir(), "world"), "mine")
	if err := os.Symlink(filepath.Dir(keep), filepath.Join(d.GameDir("beans-2"), "saves", "Linked")); err != nil {
		t.Log(err) // Windows only lets some people do it
	}
	if _, err := d.DeleteInstance("beans-2"); err != nil {
		t.Fatal(err)
	}
	put(filepath.Join(d.Trash(), gone+"x", "y"), "")
	list, err := d.ListTrash()
	if err != nil || len(list) != 4 {
		t.Fatalf("got %+v, %v", list, err)
	}
	for _, it := range list {
		if err := d.Purge(it); err != nil {
			t.Error(err)
		}
	}
	d.Leftovers()
	if left, _ := os.ReadDir(d.Trash()); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	content(keep, "mine")
	for _, bad := range []Trashed{{}, {top: ".."}, {top: "../skins"}} {
		if d.Purge(bad) == nil {
			t.Errorf("deleted %q", bad.top)
		}
	}
}
