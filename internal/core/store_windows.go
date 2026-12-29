package core

import (
	"os"
	"syscall"
)

// links tells how many names a file has, or 0 if that is not known.
func links(name string) (n int, size int64) {
	f, err := os.Open(name)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	var info syscall.ByHandleFileInformation
	if syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info) != nil {
		return 0, 0
	}
	return int(info.NumberOfLinks), int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
}
