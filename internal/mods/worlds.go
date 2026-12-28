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
		level := filepath.Join(saves, e.Name(), "level.dat")
		if info, err := os.Stat(level); err == nil && info.Mode().IsRegular() {
			list = append(list, World{e.Name(), cmp.Or(levelName(level), e.Name()), info.ModTime()})
		}
	}
	slices.SortStableFunc(list, func(a, b World) int { return b.Saved.Compare(a.Saved) })
	return list, nil
}

// levelName finds the name in a world's level.dat, or returns nothing. It looks
// for that one tag, as nothing else in the file matters here.
func levelName(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return ""
	}
	data, _ := io.ReadAll(io.LimitReader(z, 16<<20)) // what was read may have it
	_, rest, ok := bytes.Cut(data, []byte("\x08\x00\x09LevelName"))
	if !ok || len(rest) < 2 {
		return ""
	}
	n := int(binary.BigEndian.Uint16(rest))
	if len(rest) < 2+n {
		return ""
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(rest[2:2+n]), ""))
}
