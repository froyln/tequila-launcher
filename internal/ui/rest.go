package ui

import (
	"runtime"
	"runtime/debug"
	"time"
)

// restAfter is how long the window has to be still before memory is tidied.
const restAfter = 2 * time.Second

// rested is how much had been allocated in all when memory was last tidied.
var rested uint64

// rest forgets pictures that are not on screen. While the user is in another
// program, such as the game, none is kept for a quick way back.
func (a *App) rest() {
	a.drawing.Lock()
	for _, c := range []*pictures{&a.worlds, &a.web, &a.local} {
		c.forget(a.away)
	}
	away := a.away
	if away {
		a.theme.reshape() // it holds on to the last thousand lines of text
	}
	a.drawing.Unlock()
	giveBack(away)
}

// giveBack gives memory that is no longer needed back to the system. Go would keep
// it for minutes, as a program at rest never collects garbage.
func giveBack(all bool) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if all || m.TotalAlloc-rested > 1<<20 {
		debug.FreeOSMemory()
		rested = m.TotalAlloc
	}
}
