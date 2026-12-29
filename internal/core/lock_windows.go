package core

import (
	"os"
	"path/filepath"
	"syscall"
)

const sharingViolation = syscall.Errno(32)

// Lock claims the data folder until the program ends, however it ends. It
// reports false if another copy of the launcher has it, as two would undo each
// other's work. Where files cannot be locked nothing is known, so it is true.
func (d Dir) Lock() bool {
	if err := os.MkdirAll(string(d), 0o755); err != nil {
		return true // the first thing to be saved tells what is wrong
	}
	name, err := syscall.UTF16PtrFromString(filepath.Join(string(d), lockName))
	if err != nil {
		return true
	}
	// Nobody else can open a file that is not shared.
	_, err = syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	return err != sharingViolation
}
