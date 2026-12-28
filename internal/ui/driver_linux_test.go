package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPickDriver(t *testing.T) {
	t.Setenv(driverFiles, "")
	t.Setenv(driverDirs, "")
	dir := t.TempDir()
	card := func(name, driver string) {
		device := filepath.Join(dir, name, "device")
		if err := os.MkdirAll(device, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/drivers/"+driver, filepath.Join(device, "driver")); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "10_nvidia.json")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		undo := pickDriver(dir, dir)
		if got := os.Getenv(driverFiles); got != want {
			t.Errorf("got %q instead of %q", got, want)
		}
		undo()
		if got := os.Getenv(driverFiles); got != "" {
			t.Errorf("%q is left for games", got)
		}
	}
	check("")
	card("renderD128", "nvidia")
	check(file)
	card("renderD129", "amdgpu") // the window may be on either
	check("")
}
