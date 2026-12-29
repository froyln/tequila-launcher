//go:build unix

package core

import (
	"os"
	"path/filepath"
	"syscall"
)

// Lock claims the data folder until the program ends, however it ends. It
// reports false if another copy of the launcher has it, as two would undo each
// other's work. Where files cannot be locked nothing is known, so it is true.
func (d Dir) Lock() bool {
	if err := os.MkdirAll(string(d), 0o755); err != nil {
		return true // the first thing to be saved tells what is wrong
	}
	f, err := syscall.Open(filepath.Join(string(d), lockName), syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC, 0o644)
	if err != nil {
		return true
	}
	if syscall.Flock(f, syscall.LOCK_EX|syscall.LOCK_NB) == syscall.EWOULDBLOCK {
		syscall.Close(f)
		return false
	}
	return true
}
