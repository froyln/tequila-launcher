//go:build !windows

package core

import (
	"os"
	"syscall"
)

// links tells how many names a file has, or 0 if that is not known.
func links(name string) (n int, size int64) {
	info, err := os.Lstat(name)
	if err != nil {
		return 0, 0
	}
	s, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0
	}
	return int(s.Nlink), info.Size()
}
