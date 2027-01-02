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

// portableName is a folder that makes the launcher portable when it is beside the
// program: everything is kept in there, such as on a USB stick.
const portableName = "tequila-data"

// portable returns the folder beside a program, or nothing if there is none. On
// macOS the program is what the Finder shows as one, which is a folder.
func portable(program string) Dir {
	at := filepath.Dir(program)
	if app := filepath.Dir(filepath.Dir(at)); filepath.Base(at) == "MacOS" && filepath.Ext(app) == ".app" {
		at = filepath.Dir(app)
	}
	at = filepath.Join(at, portableName)
	if info, err := os.Stat(at); err != nil || !info.IsDir() {
		return ""
	}
	return Dir(at)
}

// DefaultDir returns the data folder: what TEQUILA_HOME says, one beside the
// program, or the usual one for this system.
func DefaultDir() (Dir, error) {
	if p := os.Getenv("TEQUILA_HOME"); p != "" {
		abs, err := filepath.Abs(p)
		return Dir(abs), err
	}
	if program, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(program); err == nil {
			program = real
		}
		if d := portable(program); d != "" {
			return d, nil
		}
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
