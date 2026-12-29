package core

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Walk visits everything in a folder, with its path and the one from the
// folder. Links are followed, as a copy that still leads to the original would
// change it. What is neither a file nor a folder is left out, and so are links
// that lead nowhere or in a circle.
func Walk(ctx context.Context, folder string, do func(path, rel string, info os.FileInfo) error) error {
	top, err := os.Stat(folder)
	if err != nil {
		return err
	}
	return walk(ctx, folder, "", []os.FileInfo{top}, do)
}

func walk(ctx context.Context, from, rel string, above []os.FileInfo, do func(path, rel string, info os.FileInfo) error) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		path, name := filepath.Join(from, e.Name()), filepath.Join(rel, e.Name())
		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) || e.Type()&fs.ModeSymlink != 0 && err != nil {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() ||
			info.IsDir() && slices.ContainsFunc(above, func(o os.FileInfo) bool { return os.SameFile(o, info) }) {
			continue
		}
		if err := do(path, name, info); err != nil {
			return err
		}
		if info.IsDir() {
			if err := walk(ctx, path, name, append(slices.Clip(above), info), do); err != nil {
				return err
			}
		}
	}
	return nil
}

// CopyFolder copies what is in a folder to another one, which is made. Before
// each file, next is told its size and can end the copy.
func CopyFolder(ctx context.Context, from, to string, next func(size int64) error) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	return Walk(ctx, from, func(path, rel string, info os.FileInfo) error {
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		if err := next(info.Size()); err != nil {
			return err
		}
		return copyFile(path, filepath.Join(to, rel), info)
	})
}

func copyFile(from, to string, info os.FileInfo) error {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r) // both are files, so the system can share their data
	if err := errors.Join(err, w.Close()); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime()) // worlds and pictures are sorted by it
}
