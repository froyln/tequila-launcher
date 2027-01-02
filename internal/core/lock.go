package core

import (
	"os"
	"path/filepath"
)

// launcher is kept here, as the lock ends when the file is closed.
var launcher *os.File

// Lock claims the data folder until the program ends, however it ends. It
// reports false if another copy of the launcher has it, as two would undo each
// other's work. Where files cannot be locked nothing is known, so it is true.
func (d Dir) Lock() bool {
	if err := os.MkdirAll(string(d), 0o755); err != nil {
		return true // the first thing to be saved tells what is wrong
	}
	f, free := Hold(filepath.Join(string(d), lockName))
	if f != nil {
		launcher = f
	}
	return free
}

// Unlock gives the data folder to another copy of the launcher.
func (d Dir) Unlock() {
	if launcher != nil {
		launcher.Close()
		launcher = nil
	}
}
