package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Move renames a file or folder, also to another disk, as the folder of the
// instances or one inside may be a link to one. A file replaces another one. If
// it fails, what was to be moved is still where it was.
func Move(from, to string) error {
	err := replace(from, to)
	if errors.Is(err, otherDisk) {
		return moveCopy(from, to)
	}
	return err
}

// moveCopy moves by copying. Neither place ever has only a part of it under its
// real name, and after a crash at least one has all of it. Leftovers removes what
// that leaves among the instances.
func moveCopy(from, to string) error {
	made, err := os.MkdirTemp(filepath.Dir(to), ".new-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(made)
	old, err := os.MkdirTemp(filepath.Dir(from), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(old) // no effect unless it is empty

	whole, aside := filepath.Join(made, "x"), filepath.Join(old, "x")
	if err := copyExactly(from, whole); err != nil {
		return err
	}
	if err := replace(whole, to); err != nil {
		return err
	}
	if err := os.Rename(from, aside); err != nil { // such as when a program has it open
		os.RemoveAll(to)
		return err
	}
	os.RemoveAll(old) // all of it is in the new place, so this cannot lose anything
	return nil
}

// copyExactly copies a file or folder. Unlike in CopyFolder links stay links, as
// the original goes away.
func copyExactly(from, to string) error {
	return filepath.WalkDir(from, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		info, err := e.Info()
		if err != nil {
			return err
		}
		switch {
		case e.IsDir():
			return os.Mkdir(dst, info.Mode().Perm()|0o700)
		case e.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(target, dst)
		case e.Type().IsRegular():
			return copyFile(path, dst, info)
		}
		return &fs.PathError{Op: "move", Path: path, Err: errors.ErrUnsupported}
	})
}
