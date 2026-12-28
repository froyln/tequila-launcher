package core

import (
	"errors"
	"io/fs"
)

// Memory limits for an instance, in MiB.
const (
	MinMemory = 1024
	MaxMemory = 32768
)

// Settings are the user's launcher-wide preferences.
type Settings struct {
	// Collapsed holds the names of instance groups shown closed.
	Collapsed []string `json:"collapsed"`
	// Selected is the instance shown when the launcher opens.
	Selected string `json:"selected"`
	// Still keeps the background from following the mouse.
	Still bool `json:"still"`
	// Snapshots includes snapshots when choosing a Minecraft version.
	Snapshots bool `json:"snapshots"`
	// MemoryMB is given to newly created instances.
	MemoryMB int `json:"memoryMB"`
}

// LoadSettings reads the settings. A missing file gives the defaults. If the
// file is damaged it returns the defaults together with the error.
func (d Dir) LoadSettings() (Settings, error) {
	def := Settings{MemoryMB: 4096}
	s := def
	if err := ReadJSON(d.settings(), &s); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return def, err
	}
	s.MemoryMB = min(max(s.MemoryMB, MinMemory), MaxMemory)
	return s, nil
}

func (d Dir) SaveSettings(s Settings) error { return WriteJSON(d.settings(), s) }
