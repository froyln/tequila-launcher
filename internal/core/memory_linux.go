package core

import (
	"fmt"
	"os"
)

func totalMemory() (bytes uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	fmt.Fscanf(f, "MemTotal: %d kB", &bytes)
	return bytes * 1024
}
