package core

import (
	"os"
	"syscall"
)

const sharingViolation = syscall.Errno(32)

// Hold opens a file that only one program can have at a time, and makes it if
// needed. It is held until the last program that was given it has ended. If
// another one has it, free is false. If that is not known there is no file.
func Hold(path string) (f *os.File, free bool) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, true
	}
	// Others can read it meanwhile, but not open it for writing as this does.
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, syscall.FILE_SHARE_READ, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err != sharingViolation
	}
	return os.NewFile(uintptr(h), path), true
}
