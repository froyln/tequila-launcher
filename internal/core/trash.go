package core

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// Trashed is something in the trash.
type Trashed struct {
	Path string // where it is now
	// From is where it was, below the data folder and with slashes. It is empty
	// if that is not known.
	From    string
	Deleted time.Time // zero if that is not known
	Bytes   int64
	// Instance is set for an instance.
	Instance *Instance

	top string // the name in the trash of everything that belongs to it
}

const (
	stamp = "20060102-150405.000000"
	// gone begins the names of things that are being deleted for good.
	gone = ".gone-"
)

// toTrash moves a file or folder of the data folder to the trash, and returns
// where it is now. Each gets a folder named after the time, with the path that
// it had, so that it can go back.
func (d Dir) toTrash(name string) (string, error) {
	rel, err := filepath.Rel(string(d), name)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf(lang.T("%s is not in the launcher's data folder"), name)
	}
	if err := os.MkdirAll(d.Trash(), 0o755); err != nil {
		return "", err
	}
	top := ""
	for {
		top = filepath.Join(d.Trash(), time.Now().Format(stamp))
		if err = os.Mkdir(top, 0o755); err == nil {
			break
		} else if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		time.Sleep(time.Microsecond) // two at the same moment
	}
	dst := filepath.Join(top, rel)
	if err = os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
		err = Move(name, dst)
	}
	if err != nil {
		os.RemoveAll(top) // only has empty folders, or a copy
		return "", err
	}
	return dst, nil
}

// ListTrash returns what is in the trash, the last deleted first.
func (d Dir) ListTrash() ([]Trashed, error) {
	entries, err := os.ReadDir(d.Trash())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Trashed
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), gone) {
			continue
		}
		t := Trashed{top: e.Name(), Path: filepath.Join(d.Trash(), e.Name())}
		if at, err := time.ParseInLocation(stamp, e.Name(), time.Local); err == nil && e.IsDir() {
			t.Deleted = at
			t.find()
		} else {
			t.guess()
		}
		if in := new(Instance); (t.From == "" || path.Dir(t.From) == "instances") && ReadJSON(filepath.Join(t.Path, "instance.json"), in) == nil {
			t.Instance = in
		}
		t.Bytes = Size(t.Path)
		list = append(list, t)
	}
	slices.SortStableFunc(list, func(a, b Trashed) int { return b.Deleted.Compare(a.Deleted) })
	return list, nil
}

// find follows the path in a folder of the trash to the thing itself.
func (t *Trashed) find() {
	at, from := t.Path, ""
	for {
		entries, err := os.ReadDir(at)
		if err != nil || len(entries) != 1 {
			return // somebody has changed it
		}
		at, from = filepath.Join(at, entries[0].Name()), path.Join(from, entries[0].Name())
		// Those that are moved as a whole.
		has := func(name string) bool { _, err := os.Stat(filepath.Join(at, name)); return err == nil }
		if !entries[0].IsDir() || path.Dir(from) == "instances" && has("instance.json") || path.Base(path.Dir(from)) == "saves" && has("level.dat") {
			t.Path, t.From = at, from
			return
		}
	}
}

// guess is for what earlier versions of the launcher put there, which only
// added the time to the name. That is enough for instances.
func (t *Trashed) guess() {
	name := strings.TrimSuffix(t.top, ".png")
	at := len(name) - len(stamp)
	if at < 2 || name[at-1] != '-' {
		return
	}
	when, err := time.ParseInLocation(stamp, name[at:], time.Local)
	if err != nil {
		return
	}
	t.Deleted = when
	if _, err := os.Stat(filepath.Join(t.Path, "instance.json")); err == nil {
		t.From = "instances/" + name[:at-1]
	}
}

// Name is the name of the file or folder that it had.
func (t Trashed) Name() string {
	if t.From != "" {
		return path.Base(t.From)
	}
	return t.top
}

// Owner returns the ID of the instance that a file belongs to, if any, and its
// path in the game folder.
func (t Trashed) Owner() (id, inside string) {
	parts := strings.SplitN(t.From, "/", 4)
	if len(parts) == 4 && parts[0] == "instances" && parts[2] == "minecraft" {
		return parts[1], parts[3]
	}
	return "", ""
}

// World reports whether it is a world.
func (t Trashed) World() bool {
	_, inside := t.Owner()
	return path.Dir(inside) == "saves"
}

// TrashWorld moves a world of an instance to the trash and returns where it went.
func (d Dir) TrashWorld(id, folder string) (string, error) {
	if err := checkID(id); err != nil {
		return "", err
	}
	if !filepath.IsLocal(folder) || filepath.Base(folder) != folder || folder == "." {
		return "", fmt.Errorf(lang.T("%q is not the folder of a world"), folder)
	}
	return d.toTrash(filepath.Join(d.GameDir(id), "saves", folder))
}

// Restore puts something back where it was. If an instance, skin, screenshot or world
// has taken the name since, it gets a new one.
func (d Dir) Restore(t Trashed) error {
	from := filepath.FromSlash(t.From)
	if from == "" || !filepath.IsLocal(from) {
		return errors.New(lang.T("it is not known where it was"))
	}
	folder, _, _ := strings.Cut(t.From, "/")
	rename := folder == "instances" || folder == "skins"
	if id, inside := t.Owner(); id != "" {
		if _, err := os.Stat(filepath.Join(d.InstanceDir(id), "instance.json")); err != nil {
			return errors.New(lang.T("the instance it belongs to is not there any more"))
		}
		// A new folder in saves would look like a broken world.
		if parts := strings.Split(inside, "/"); parts[0] == "saves" && len(parts) > 2 {
			if _, err := os.Stat(filepath.Join(d.GameDir(id), "saves", parts[1])); err != nil {
				return errors.New(lang.T("the world it belongs to is not there any more"))
			}
		}
		rename = strings.HasPrefix(inside, "screenshots/") || t.World()
	}
	to := filepath.Join(string(d), from)
	ext := filepath.Ext(to)
	if t.Instance != nil || t.World() {
		ext = "" // a folder may have a dot in its name
	}
	base := strings.TrimSuffix(to, ext)
	for n := 2; ; n++ {
		_, err := os.Lstat(to)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return err
		}
		if !rename {
			return fmt.Errorf(lang.T("there is another %s in its place"), filepath.Base(to))
		}
		to = fmt.Sprintf("%s-%d%s", base, n, ext)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if err := Move(t.Path, to); err != nil {
		return err
	}
	// What is left are empty folders, and nobody misses them.
	if top := filepath.Join(d.Trash(), t.top); top != t.Path {
		_ = os.RemoveAll(top)
	}
	return nil
}

// Purge deletes something in the trash for good.
func (d Dir) Purge(t Trashed) error {
	if t.top == "" || filepath.Base(t.top) != t.top || !filepath.IsLocal(t.top) {
		return errors.New(lang.T("it is not in the trash"))
	}
	// Under another name first, as half of an instance should not be put back.
	doomed := filepath.Join(d.Trash(), gone+t.top)
	if err := os.Rename(filepath.Join(d.Trash(), t.top), doomed); err != nil {
		return err
	}
	return os.RemoveAll(doomed)
}

// finishPurge deletes what was being deleted when the launcher last closed.
func (d Dir) finishPurge() {
	entries, _ := os.ReadDir(d.Trash()) // then there is nothing to delete
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), gone) {
			os.RemoveAll(filepath.Join(d.Trash(), e.Name()))
		}
	}
}
