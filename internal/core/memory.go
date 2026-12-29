package core

import "sync"

// ComputerMB is how much memory the computer has, rounded up to whole
// gigabytes, as systems report a little less than is built in. Zero means that
// it could not be found out.
var ComputerMB = sync.OnceValue(func() int {
	const gb = 1 << 30
	return int((totalMemory()+gb-1)/gb) * 1024
})

// MemoryLimit is the most an instance can be given on this computer.
func MemoryLimit() int {
	if mb := ComputerMB(); mb >= MinMemory {
		return min(mb, MaxMemory)
	}
	return MaxMemory
}

// defaultMemory is what new instances get at first. Minecraft with mods likes
// 4 GB, but on a small computer the system needs a part as well.
func defaultMemory() int {
	if mb := ComputerMB(); mb > 0 {
		return min(max(mb/2, MinMemory), 4096)
	}
	return 4096
}
