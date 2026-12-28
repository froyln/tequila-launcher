package ui

import (
	"os"
	"path/filepath"
)

// The variables that tell the system's EGL library which drivers to load.
const (
	driverFiles = "__EGL_VENDOR_LIBRARY_FILENAMES"
	driverDirs  = "__EGL_VENDOR_LIBRARY_DIRS"
)

// oneDriver keeps EGL from loading the driver for other graphics cards, which
// takes about 30 MB, when the computer only has one from NVIDIA. The function
// it returns undoes this, so that games do not inherit it.
func oneDriver() (undo func()) {
	return pickDriver("/sys/class/drm", "/etc/glvnd/egl_vendor.d", "/usr/share/glvnd/egl_vendor.d")
}

func pickDriver(cards string, vendors ...string) (undo func()) {
	undo = func() {}
	if os.Getenv(driverFiles) != "" || os.Getenv(driverDirs) != "" {
		return undo // the user has chosen
	}
	links, _ := filepath.Glob(filepath.Join(cards, "renderD*", "device", "driver"))
	for _, l := range links {
		if to, err := os.Readlink(l); err != nil || filepath.Base(to) != "nvidia" {
			return undo
		}
	}
	if len(links) == 0 {
		return undo
	}
	for _, dir := range vendors {
		file := filepath.Join(dir, "10_nvidia.json")
		if _, err := os.Stat(file); err == nil {
			os.Setenv(driverFiles, file)
			return func() { os.Unsetenv(driverFiles) }
		}
	}
	return undo
}
