//go:build !windows

package core

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Downloads returns the folder where browsers put files.
func Downloads() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if runtime.GOOS != "darwin" {
		config := os.Getenv("XDG_CONFIG_HOME")
		if !filepath.IsAbs(config) {
			config = filepath.Join(home, ".config")
		}
		if dir := userDir(filepath.Join(config, "user-dirs.dirs"), home); dir != "" {
			return dir
		}
	}
	return filepath.Join(home, "Downloads")
}

// userDir reads the folder for downloads from the file in which Linux desktops
// keep the names of such folders, as these depend on the language.
func userDir(file, home string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	for s := bufio.NewScanner(f); s.Scan(); {
		dir, ok := strings.CutPrefix(strings.TrimSpace(s.Text()), `XDG_DOWNLOAD_DIR="`)
		if !ok {
			continue
		}
		dir = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\$`, `$`, "\\`", "`").Replace(strings.TrimSuffix(dir, `"`))
		if rest, ok := strings.CutPrefix(dir, "$HOME"); ok {
			dir = filepath.Join(home, rest)
		}
		if filepath.IsAbs(dir) && dir != filepath.Clean(home) { // that one means that there is none
			return dir
		}
	}
	return ""
}
