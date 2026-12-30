//go:build unix

package core

import "syscall"

// otherDisk is the error for renaming something to another disk.
const otherDisk = syscall.EXDEV

// FreeBytes tells how much more the disk of a folder can hold, or -1.
func FreeBytes(folder string) int64 {
	var s syscall.Statfs_t
	if err := syscall.Statfs(folder, &s); err != nil {
		return -1
	}
	return int64(s.Bavail) * int64(s.Bsize)
}
