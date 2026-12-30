package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMoveCopy(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	from, to := filepath.Join(dir, "a", "world"), filepath.Join(dir, "b", "world")
	file, mine := filepath.Join("region", "r.mca"), filepath.Join(outside, "mine")
	for _, name := range []string{filepath.Join(from, file), mine} {
		if err := WriteFile(name, []byte("old")); err != nil {
			t.Fatal(err)
		}
	}
	when := time.Date(2020, 1, 2, 3, 4, 6, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(from, file), when, when); err != nil {
		t.Fatal(err)
	}
	linked := os.Symlink(outside, filepath.Join(from, "link")) == nil // Windows only lets some people do it

	// If the new place cannot be used, nothing changes.
	if err := WriteFile(filepath.Join(to, "taken"), nil); err != nil {
		t.Fatal(err)
	}
	if moveCopy(from, to) == nil {
		t.Error("replaced a folder")
	}
	if data, err := os.ReadFile(filepath.Join(from, file)); err != nil || string(data) != "old" {
		t.Fatalf("a failure left %q, %v", data, err)
	}
	if err := os.RemoveAll(to); err != nil {
		t.Fatal(err)
	}

	if err := moveCopy(from, to); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(to, file)); err != nil || info.Size() != 3 || !info.ModTime().Equal(when) {
		t.Errorf("got %v, %v", info, err)
	}
	if linked {
		if target, err := os.Readlink(filepath.Join(to, "link")); err != nil || target != outside {
			t.Errorf("the link leads to %q, %v", target, err)
		}
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("followed a link:", err)
	}
	for folder, want := range map[string]int{"a": 0, "b": 1} {
		if left, err := os.ReadDir(filepath.Join(dir, folder)); err != nil || len(left) != want {
			t.Errorf("%s has %v, %v", folder, left, err)
		}
	}
}

// TestTrashOtherDisk needs two disks, which Linux has in memory.
func TestTrashOtherDisk(t *testing.T) {
	d := Dir(t.TempDir())
	other, err := os.MkdirTemp("/dev/shm", "tequila-test-*")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(other)
	if err := os.Symlink(other, d.Instances()); err != nil {
		t.Skip(err)
	}
	in, err := d.CreateInstance(Instance{Name: "Beans", GameVersion: "1.21.1", Loader: Fabric, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.DeleteInstance(in.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(other); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	list, err := d.ListTrash()
	if err != nil || len(list) != 1 || list[0].Instance == nil {
		t.Fatalf("got %+v, %v", list, err)
	}
	if err := d.Restore(list[0]); err != nil {
		t.Fatal(err)
	}
	if back, err := d.ListInstances(); err != nil || len(back) != 1 || back[0].ID != in.ID {
		t.Errorf("got %+v, %v", back, err)
	}
	if left, _ := os.ReadDir(d.Trash()); len(left) != 0 {
		t.Errorf("the trash has %v", left)
	}
}
