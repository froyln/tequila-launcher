package mods

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/froyln/tequila-launcher/internal/core"
)

// elsewhere replaces a folder of the game with a link to one on another disk.
// Linux has such a disk in memory.
func elsewhere(t *testing.T, d core.Dir, id, folder string) {
	t.Helper()
	other, err := os.MkdirTemp("/dev/shm", "tequila-test-*")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.RemoveAll(other) })
	at := filepath.Join(d.GameDir(id), folder)
	if err := errors.Join(core.CopyFolder(t.Context(), at, other, func(int64) error { return nil }), os.RemoveAll(at)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, at); err != nil {
		t.Skip(err)
	}
}

func TestLinkedMods(t *testing.T) {
	d, in, s := setup(t)
	install := func(version int) error {
		w := want("sodium")
		w[0].Version = &s.all["sodium"][version]
		_, err := Install(t.Context(), d, s, in, w, &Job{})
		return err
	}
	if err := install(2); err != nil {
		t.Fatal(err)
	}
	elsewhere(t, d, in.ID, "mods")
	for range 2 { // the second time it is there already
		if err := install(1); err != nil {
			t.Fatal(err)
		}
		if got := names(t, d, in.ID); !slices.Equal(got, []string{"sodium-2.jar"}) {
			t.Fatalf("has %v", got)
		}
	}
}

// TestInstallFails makes sure that the old version stays if the new one cannot
// get its place.
func TestInstallFails(t *testing.T) {
	d, in, s := setup(t)
	w := want("sodium")
	w[0].Version = &s.all["sodium"][2]
	if _, err := Install(t.Context(), d, s, in, w, &Job{}); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFile(filepath.Join(d.GameDir(in.ID), "mods", "sodium-2.jar", "x"), nil); err != nil { // a folder with its name
		t.Fatal(err)
	}
	w[0].Version = &s.all["sodium"][1]
	if _, err := Install(t.Context(), d, s, in, w, &Job{}); err == nil {
		t.Error("replaced a folder")
	}
	if got := names(t, d, in.ID); !slices.Equal(got, []string{"sodium-1.jar", "sodium-2.jar"}) {
		t.Errorf("has %v", got)
	}
}

func TestLinkedSaves(t *testing.T) {
	d, in, _ := setup(t)
	makeWorld(t, d, in.ID, "farm", "Farm", 1)
	if err := MakeBackup(t.Context(), d, in.ID, "farm", &Job{}); err != nil {
		t.Fatal(err)
	}
	elsewhere(t, d, in.ID, "saves")
	list, err := Backups(d, in.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("got %+v, %v", list, err)
	}
	for what, do := range map[string]func(context.Context) error{
		"beside":   func(ctx context.Context) error { return Restore(ctx, d, in.ID, list[0], false, &Job{}) },
		"in place": func(ctx context.Context) error { return Restore(ctx, d, in.ID, list[0], true, &Job{}) },
		"copy":     func(ctx context.Context) error { return CopyWorld(ctx, d, in.ID, "farm", in.ID, &Job{}) },
	} {
		if err := do(t.Context()); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	if worlds, err := Worlds(d, in.ID); err != nil || len(worlds) != 3 {
		t.Errorf("worlds %+v, %v", worlds, err)
	}
	if left, _ := filepath.Glob(filepath.Join(d.GameDir(in.ID), "saves", ".new-*")); len(left) > 0 {
		t.Errorf("left %v", left)
	}
	if trash, err := d.ListTrash(); err != nil || len(trash) != 1 || !trash[0].World() {
		t.Errorf("trash %+v, %v", trash, err)
	}
}
