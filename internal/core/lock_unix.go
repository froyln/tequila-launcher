//go:build unix

package core

import (
	"os"
	"syscall"
)

// Hold opens a file that only one program can have at a time, and makes it if
// needed. It is held until the last program that was given it has ended. If
// another one has it, free is false. If that is not known there is no file.
func Hold(path string) (f *os.File, free bool) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, true
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err != syscall.EWOULDBLOCK
	}
	return f, true
}
