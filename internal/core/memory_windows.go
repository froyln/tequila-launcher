package core

import (
	"syscall"
	"unsafe"
)

func totalMemory() uint64 {
	// The layout of MEMORYSTATUSEX.
	var s struct {
		length, load       uint32
		total, available   uint64
		totalPage, page    uint64
		totalVirtual, free uint64
		extended           uint64
	}
	s.length = uint32(unsafe.Sizeof(s))
	ok, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&s)))
	if ok == 0 {
		return 0
	}
	return s.total
}
