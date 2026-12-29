//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUserDir(t *testing.T) {
	file := filepath.Join(t.TempDir(), "user-dirs.dirs")
	for line, want := range map[string]string{
		`XDG_DOWNLOAD_DIR="$HOME/Descargas"`:    "/home/bob/Descargas",
		`XDG_DOWNLOAD_DIR="/data/My \"files\""`: `/data/My "files"`,
		`XDG_DOWNLOAD_DIR="$HOME/"`:             "", // the desktop's way to turn it off
		`#XDG_DOWNLOAD_DIR="$HOME/no"`:          "",
		`XDG_MUSIC_DIR="$HOME/Music"`:           "",
	} {
		if err := os.WriteFile(file, []byte("# a comment\n"+line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := userDir(file, "/home/bob"); got != want {
			t.Errorf("%s gives %q", line, got)
		}
	}
}
