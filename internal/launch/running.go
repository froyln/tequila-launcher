package launch

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// lookEvery is how often a game that was found again is looked at.
const lookEvery = time.Second

// runningFile is held by the game of an instance for as long as it runs, and
// has the number of its process in it. The number alone would not do, as
// systems give it to another program later.
func runningFile(d core.Dir, id string) string { return filepath.Join(d.InstanceDir(id), "running") }

// Running finds the game of an instance that was started by a launcher that
// has been closed since. It returns nil if there is none. If the game has ended
// in the meantime, missed is how long it ran.
func Running(d core.Dir, id string) (r *Process, missed time.Duration) {
	path := runningFile(d, id)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0
	}
	var since time.Time // the file is written when the game starts
	if info, err := os.Stat(path); err == nil {
		since = info.ModTime()
	}
	if ended(path) {
		// The last thing a game does is to write that it stops.
		if log, err := os.Stat(filepath.Join(d.GameDir(id), "logs", "latest.log")); err == nil && !since.IsZero() {
			missed = max(log.ModTime().Sub(since), 0)
		}
		return nil, missed
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return nil, 0
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return nil, 0
	}
	r = &Process{Since: since, process: p, done: make(chan struct{})}
	r.log.add(lang.T("Tequila was closed while this game was running. What the game has written is in the folder logs of the instance."))
	go func() {
		for !ended(path) {
			time.Sleep(lookEvery)
		}
		close(r.done)
	}()
	return r, 0
}

// ended reports whether no game holds the file, and removes it then.
func ended(path string) bool {
	f, free := core.Hold(path)
	if f != nil {
		f.Close()
		os.Remove(path)
	}
	return free
}
