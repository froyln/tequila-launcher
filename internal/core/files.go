package core

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Shot is a screenshot taken in an instance.
type Shot struct {
	Instance string // ID
	Path     string
	Taken    time.Time
}

// Shots lists the screenshots of one instance, newest first.
func (d Dir) Shots(id string) []Shot {
	dir := filepath.Join(d.GameDir(id), "screenshots")
	// No folder just means that no screenshot was taken yet.
	files, _ := os.ReadDir(dir)
	var list []Shot
	for _, f := range files {
		info, err := f.Info()
		if err != nil || !info.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(f.Name()), ".png") {
			continue
		}
		list = append(list, Shot{id, filepath.Join(dir, f.Name()), info.ModTime()})
	}
	slices.SortStableFunc(list, func(a, b Shot) int { return b.Taken.Compare(a.Taken) })
	return list
}

func (d Dir) Skins() string { return filepath.Join(string(d), "skins") }

// ListSkins returns the file names of all saved skins, sorted.
func (d Dir) ListSkins() ([]string, error) {
	files, err := os.ReadDir(d.Skins())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var list []string
	for _, f := range files {
		if !f.IsDir() && !strings.HasPrefix(f.Name(), ".") && strings.EqualFold(filepath.Ext(f.Name()), ".png") {
			list = append(list, f.Name())
		}
	}
	return list, nil
}

// AddSkin saves a skin under a free file name based on name, and returns it.
func (d Dir) AddSkin(name string, data []byte) (string, error) {
	base := slug(name)
	for n := 1; ; n++ {
		file := base + ".png"
		if n > 1 {
			file = fmt.Sprintf("%s-%d.png", base, n)
		}
		path := filepath.Join(d.Skins(), file)
		if _, err := os.Lstat(path); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return file, WriteFile(path, data)
	}
}

// TrashFile moves a file from the data folder to the trash.
func (d Dir) TrashFile(path string) error {
	rel, err := filepath.Rel(string(d), path)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("%s is not in the launcher's data folder", path)
	}
	if info, err := os.Lstat(path); err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", path)
	}
	_, err = d.toTrash(path)
	return err
}

// toTrash moves a file or folder to the trash, under a name of its own.
func (d Dir) toTrash(path string) (string, error) {
	if err := os.MkdirAll(d.Trash(), 0o755); err != nil {
		return "", err
	}
	ext := filepath.Ext(path)
	if ext != ".png" {
		ext = "" // a folder may have a dot in its name
	}
	base := strings.TrimSuffix(filepath.Base(path), ext)
	dst := filepath.Join(d.Trash(), base+"-"+time.Now().Format("20060102-150405.000000")+ext)
	return dst, os.Rename(path, dst)
}
