package ui

import (
	"runtime"
	"runtime/debug"
	"time"
)

// restAfter is how long the window has to be still before memory is tidied.
const restAfter = 2 * time.Second

// rest gives memory that is no longer needed back to the system. Go would keep
// it for minutes, as a program at rest never collects garbage.
func rest() {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if m.HeapSys-m.HeapReleased-m.HeapInuse > 4<<20 || m.HeapAlloc > m.NextGC*3/4 {
		debug.FreeOSMemory()
	}
}
