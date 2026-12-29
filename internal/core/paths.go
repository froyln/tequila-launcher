// Package core stores everything the launcher keeps on disk: its data
// folder, settings and instances. It does not use the network or the UI.
package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// Dir is the root of the launcher's data folder.
type Dir string

func (d Dir) Instances() string { return filepath.Join(string(d), "instances") }
func (d Dir) Trash() string     { return filepath.Join(string(d), "trash") }
func (d Dir) Cache() string     { return filepath.Join(string(d), "cache") }

// lockName is a file that only one running launcher can have.
const lockName = "launcher.lock"

func (d Dir) settings() string { return filepath.Join(string(d), "settings.json") }

// DefaultDir returns the data folder for this system. TEQUILA_HOME replaces it.
func DefaultDir() (Dir, error) {
	if p := os.Getenv("TEQUILA_HOME"); p != "" {
		abs, err := filepath.Abs(p)
		return Dir(abs), err
	}
	var base string
	switch runtime.GOOS {
	case "windows":
		base = os.Getenv("LOCALAPPDATA")
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil {
			base = filepath.Join(home, "Library", "Application Support")
		}
	default:
		base = os.Getenv("XDG_DATA_HOME")
		// The XDG specification says relative paths must be ignored.
		if home, err := os.UserHomeDir(); !filepath.IsAbs(base) && err == nil {
			base = filepath.Join(home, ".local", "share")
		}
	}
	if base == "" {
		return "", errors.New(lang.T("cannot find your data folder; set TEQUILA_HOME to choose one"))
	}
	return Dir(filepath.Join(base, "tequila-launcher")), nil
}

// WriteJSON replaces path with the JSON encoding of v.
func WriteJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(path, append(data, '\n'))
}

// WriteFile replaces path with data. The file is flushed and renamed into
// place, so a crash cannot leave it half written.
func WriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no effect once renamed
	_, err = f.Write(data)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return replace(f.Name(), path)
}

// replace renames a file over another one. Windows refuses that if the other is
// read-only, as shared mods are.
func replace(from, to string) error {
	err := os.Rename(from, to)
	if runtime.GOOS == "windows" && errors.Is(err, os.ErrPermission) && os.Chmod(to, 0o644) == nil {
		err = os.Rename(from, to)
	}
	return err
}

// ReadJSON decodes the file at path into v.
func ReadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
