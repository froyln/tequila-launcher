package mods

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/core"
)

func TestBackups(t *testing.T) {
	d := core.Dir(t.TempDir())
	create := func(name string) core.Instance {
		in, err := d.CreateInstance(core.Instance{Name: name, GameVersion: "1.21.1", Loader: core.Vanilla, MemoryMB: 2048})
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	in, other := create("Beans"), create("Other")
	makeWorld(t, d, in.ID, "My farm 1.0", "\x0a\x00\x07Version\x08\x00\x06Series\x00\x04main\x03\x00\x02Id\x00\x00\x0fs\x08\x00\x04Name\x00\x061.21.1\x00\x08\x00\x09LevelName\x00\x04Farm", 5)
	saves := filepath.Join(d.GameDir(in.ID), "saves")
	put := func(name, text string) {
		t.Helper()
		if err := core.WriteFile(name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	region := func(folder string) string { return filepath.Join(saves, folder, "region", "r.0.0.mca") }
	put(region("My farm 1.0"), "old")
	put(filepath.Join(saves, "My farm 1.0", "session.lock"), "x")
	if err := os.Mkdir(filepath.Join(saves, "My farm 1.0", "poi"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := func(name, want string) {
		t.Helper()
		if data, err := os.ReadFile(name); err != nil || string(data) != want {
			t.Errorf("%s has %q, %v", name, data, err)
		}
	}
	worlds := func(id string, want int) []World {
		t.Helper()
		list, err := Worlds(d, id)
		if err != nil || len(list) != want {
			t.Fatalf("worlds %+v, %v", list, err)
		}
		return list
	}

	j := &Job{}
	if err := MakeBackup(t.Context(), d, in.ID, "My farm 1.0", j); err != nil {
		t.Fatal(err)
	}
	if err := MakeBackup(t.Context(), d, in.ID, "My farm 1.0", j); err != nil { // in the same second
		t.Fatal(err)
	}
	put(filepath.Join(backups(d, in.ID), "notes.zip"), "no zip")
	list, err := Backups(d, in.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("backups %+v, %v", list, err)
	}
	b := list[0]
	if b.Folder != "My farm 1.0" || b.Name != "Farm" || b.GameVersion != "1.21.1" || b.Bytes == 0 || time.Since(b.Made) > time.Minute {
		t.Errorf("backup %+v", b)
	}

	// Beside the world, and in place of it.
	put(region("My farm 1.0"), "new")
	if err := Restore(t.Context(), d, in.ID, b, false, &Job{}); err != nil {
		t.Fatal(err)
	}
	content(region("My farm 1.0"), "new")
	content(region("My farm 1.0-2"), "old")
	for _, w := range worlds(in.ID, 2) {
		if w.Name != "Farm" || w.GameVersion != "1.21.1" || w.Saved.UTC().Day() != 5 {
			t.Errorf("world %+v", w)
		}
	}
	if _, err := os.Stat(filepath.Join(saves, "My farm 1.0-2", "session.lock")); err == nil {
		t.Error("the lock was kept")
	}
	if _, err := os.Stat(filepath.Join(saves, "My farm 1.0-2", "poi")); err != nil {
		t.Error("the empty folder is gone")
	}
	if err := Restore(t.Context(), d, in.ID, b, true, &Job{}); err != nil {
		t.Fatal(err)
	}
	content(region("My farm 1.0"), "old")
	worlds(in.ID, 2)

	// The replaced one can come back, next to the others.
	trash, err := d.ListTrash()
	if err != nil || len(trash) != 1 || !trash[0].World() || trash[0].Name() != "My farm 1.0" {
		t.Fatalf("trash %+v, %v", trash, err)
	}
	if err := d.Restore(trash[0]); err != nil {
		t.Fatal(err)
	}
	content(region("My farm 1.0-3"), "new")

	// Even a world of a single file is one thing in the trash.
	makeWorld(t, d, in.ID, "tiny", "", 1)
	if _, err := d.TrashWorld(in.ID, "tiny"); err != nil {
		t.Fatal(err)
	}
	if trash, _ = d.ListTrash(); len(trash) != 1 || !trash[0].World() || trash[0].Name() != "tiny" {
		t.Fatalf("trash %+v", trash)
	}
	for _, bad := range []string{"", ".", "..", "a/b"} {
		if _, err := d.TrashWorld(in.ID, bad); err == nil {
			t.Errorf("moved %q", bad)
		}
	}

	if err := CopyWorld(t.Context(), d, in.ID, "My farm 1.0", other.ID, &Job{}); err != nil {
		t.Fatal(err)
	}
	content(filepath.Join(d.GameDir(other.ID), "saves", "My farm 1.0", "region", "r.0.0.mca"), "old")
	if err := CopyWorld(t.Context(), d, in.ID, "gone", other.ID, &Job{}); err == nil {
		t.Error("copied nothing")
	}

	// Whatever is stopped or fails leaves nothing.
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	for what, err := range map[string]error{
		"backup": MakeBackup(stopped, d, in.ID, "My farm 1.0", &Job{}), "restore": Restore(stopped, d, in.ID, b, true, &Job{}),
		"copy": CopyWorld(stopped, d, in.ID, "My farm 1.0", other.ID, &Job{}),
	} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v", what, err)
		}
	}
	worlds(in.ID, 3)
	worlds(other.ID, 1)
	if list, _ := Backups(d, in.ID); len(list) != 2 {
		t.Errorf("%d backups", len(list))
	}
	for _, folder := range []string{d.Instances(), backups(d, in.ID)} {
		if left, _ := filepath.Glob(filepath.Join(folder, ".new-*")); len(left) > 0 {
			t.Errorf("left %q", left)
		}
	}
}

func TestDownloadedWorld(t *testing.T) {
	d := core.Dir(t.TempDir())
	in, err := d.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Vanilla, MemoryMB: 2048})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "Sky block.zip")
	save := func(names ...string) {
		t.Helper()
		out, err := os.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(out)
		for _, n := range names {
			w, _ := z.Create(n)
			w.Write([]byte("x"))
		}
		if err := errors.Join(z.Close(), out.Close()); err != nil {
			t.Fatal(err)
		}
	}
	for want, names := range map[string][]string{
		"Map":       {"readme.txt", "download/Map/level.dat", "download/Map/data/x.dat", "download/Map/old/level.dat"},
		"Sky block": {"level.dat", "data/x.dat"},
		"hidden":    {".hidden/level.dat", ".hidden/data/x.dat"},
	} {
		save(names...)
		b, err := ReadBackup(file)
		if err != nil || b.Folder != want {
			t.Fatalf("%s: %+v, %v", want, b, err)
		}
		if err := Restore(t.Context(), d, in.ID, b, false, &Job{}); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"level.dat", "data/x.dat"} {
			if _, err := os.Stat(filepath.Join(d.GameDir(in.ID), "saves", want, name)); err != nil {
				t.Error(err)
			}
		}
	}
	save("readme.txt")
	if _, err := ReadBackup(file); err != errNoWorld {
		t.Errorf("no world: %v", err)
	}
	for _, bad := range []string{"W/../../../evil", "W/a:b", `W/a\..\b`} {
		save("W/level.dat", bad)
		b, err := ReadBackup(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := Restore(t.Context(), d, in.ID, b, false, &Job{}); err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if list, _ := Worlds(d, in.ID); len(list) != 3 {
		t.Errorf("worlds %+v", list)
	}
}
