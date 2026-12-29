package mods

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/core"
)

// World is a world of an instance. Data packs belong to one.
type World struct {
	Folder string
	Name   string // that the player gave it
	Saved  time.Time
	// GameVersion is what it was last saved with, or empty for very old ones.
	GameVersion string
}

// Worlds lists the worlds of an instance, the last played first.
func Worlds(d core.Dir, id string) ([]World, error) {
	saves := filepath.Join(d.GameDir(id), "saves")
	entries, err := os.ReadDir(saves)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var list []World
	for _, e := range entries {
		if w, err := ReadWorld(filepath.Join(saves, e.Name())); err == nil {
			list = append(list, w)
		}
	}
	slices.SortStableFunc(list, func(a, b World) int { return b.Saved.Compare(a.Saved) })
	return list, nil
}

// readLevel finds the name of a world and the version it was last saved with in
// its level.dat. It looks for just those tags, as nothing else matters here, and
// leaves empty what it does not find.
func readLevel(r io.Reader) (name, version string) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return "", ""
	}
	data, _ := io.ReadAll(io.LimitReader(z, 16<<20)) // what was read may have it
	name = tag(data, "LevelName")
	// The version has a few short values, and a name is one of them.
	if _, rest, ok := bytes.Cut(data, []byte("\x0a\x00\x07Version")); ok {
		version = tag(rest[:min(len(rest), 200)], "Name")
	}
	return name, version
}

// tag returns the first text with that key.
func tag(data []byte, key string) string {
	_, rest, ok := bytes.Cut(data, append([]byte{8, 0, byte(len(key))}, key...))
	if !ok || len(rest) < 2 {
		return ""
	}
	n := int(binary.BigEndian.Uint16(rest))
	if len(rest) < 2+n {
		return ""
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(rest[2:2+n]), ""))
}

// ReadWorld describes the world in a folder.
func ReadWorld(folder string) (World, error) {
	level := filepath.Join(folder, "level.dat")
	info, err := os.Stat(level)
	if err != nil {
		return World{}, err
	}
	if !info.Mode().IsRegular() {
		return World{}, os.ErrNotExist
	}
	w := World{Folder: filepath.Base(folder), Saved: info.ModTime()}
	if f, err := os.Open(level); err == nil {
		w.Name, w.GameVersion = readLevel(f)
		f.Close()
	}
	w.Name = cmp.Or(w.Name, w.Folder)
	return w, nil
}
