package core

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Downloads returns the folder where browsers put files.
func Downloads() string {
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, windows.KF_FLAG_DEFAULT); err == nil {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Downloads")
}
