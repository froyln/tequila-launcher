package core

import (
	"syscall"
	"unsafe"
)

var freeSpace = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

// otherDisk is the error for renaming something to another disk.
const otherDisk = syscall.Errno(17) // ERROR_NOT_SAME_DEVICE

// FreeBytes tells how much more the disk of a folder can hold, or -1.
func FreeBytes(folder string) int64 {
	name, err := syscall.UTF16PtrFromString(folder)
	if err != nil {
		return -1
	}
	var free uint64
	if ok, _, _ := freeSpace.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&free)), 0, 0); ok == 0 {
		return -1
	}
	return int64(free)
}
