package mods

import (
	"archive/zip"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// Backup is a zip file with a world in it, made by the launcher, by Minecraft or
// by somebody who offers the world.
type Backup struct {
	Path        string
	Folder      string // of the world
	Name        string // of the world, that the player gave it
	GameVersion string // that the world was last saved with, if known
	Made        time.Time
	Bytes       int64

	inside string // where the world is in the file, with a slash at the end unless empty
}

// maxWorld is more than any world needs, and less than what a file made to fill
// the disk would have.
const maxWorld = 64 << 30

var errNoWorld error = lang.Error("there is no world in this file")

// backups is the folder that Minecraft itself uses.
func backups(d core.Dir, id string) string { return filepath.Join(d.GameDir(id), "backups") }

// Backups lists the backups of an instance, the newest first.
func Backups(d core.Dir, id string) ([]Backup, error) {
	entries, err := os.ReadDir(backups(d, id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var list []Backup
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || !strings.EqualFold(filepath.Ext(e.Name()), ".zip") {
			continue
		}
		// Other files in that folder are nobody's business here.
		if b, err := ReadBackup(filepath.Join(backups(d, id), e.Name())); err == nil {
			list = append(list, b)
		}
	}
	slices.SortStableFunc(list, func(a, b Backup) int { return b.Made.Compare(a.Made) })
	return list, nil
}

// ReadBackup tells which world is in a file.
func ReadBackup(name string) (Backup, error) {
	info, err := os.Stat(name)
	if err != nil {
		return Backup{}, err
	}
	z, err := zip.OpenReader(name)
	if err != nil {
		return Backup{}, errNoWorld
	}
	defer z.Close()
	var level *zip.File
	depth := func(f *zip.File) int { return strings.Count(f.Name, "/") }
	for _, f := range z.File {
		if path.Base(f.Name) == "level.dat" && f.Mode().IsRegular() && (level == nil || depth(f) < depth(level)) {
			level = f
		}
	}
	if level == nil {
		return Backup{}, errNoWorld
	}
	b := Backup{Path: name, Made: info.ModTime(), Bytes: info.Size(), inside: strings.TrimSuffix(level.Name, "level.dat")}
	b.Folder = path.Base(strings.TrimSuffix(b.inside, "/"))
	if b.inside == "" {
		b.Folder = strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	}
	b.Folder = cmp.Or(strings.TrimLeft(fileName(b.Folder), "."), "World")
	if f, err := level.Open(); err == nil {
		b.Name, b.GameVersion = readLevel(f)
		f.Close()
	}
	b.Name = cmp.Or(b.Name, b.Folder)
	return b, nil
}

// worldFolder returns where a world is.
func worldFolder(d core.Dir, id, folder string) (string, error) {
	at := filepath.Join(d.GameDir(id), "saves", folder)
	if !allowed(folder) || strings.Contains(folder, "/") {
		return "", fmt.Errorf(lang.T("the folder %q has a name that does not work on every system. Rename it first"), folder)
	}
	if info, err := os.Stat(filepath.Join(at, "level.dat")); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf(lang.T("the world %s is not there any more"), folder)
	}
	return at, nil
}

// skipped is a file with which the game shows that it uses a world.
const skipped = "session.lock"

// MakeBackup puts a world of an instance that is not running into a zip file,
// just as Minecraft does it.
func MakeBackup(ctx context.Context, d core.Dir, id, folder string, j *Job) (err error) {
	defer claim(d, id)()
	world, err := worldFolder(d, id, folder)
	if err != nil {
		return err
	}
	j.Expect(core.Size(world))
	to := backups(d, id)
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	// Half a backup must never look like one.
	out, err := os.CreateTemp(to, ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name()) // no effect once renamed
	defer out.Close()
	z := zip.NewWriter(out)
	err = core.Walk(ctx, world, func(at, rel string, info os.FileInfo) error {
		name := filepath.ToSlash(rel)
		if name == skipped {
			return nil
		}
		if !allowed(name) {
			return fmt.Errorf(lang.T("%q has a name that does not work on every system. Rename it first"), name)
		}
		if info.IsDir() {
			_, err := z.CreateHeader(&zip.FileHeader{Name: folder + "/" + name + "/", Modified: info.ModTime()})
			return err
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: folder + "/" + name, Method: zip.Deflate, Modified: info.ModTime()})
		if err != nil {
			return err
		}
		in, err := os.Open(at)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(w, &counted{ctx, in, j})
		return err
	})
	if err := errors.Join(err, z.Close(), out.Sync(), out.Close()); err != nil {
		return err
	}
	name := time.Now().Format("2006-01-02_15-04-05") + "_" + folder
	return os.Rename(out.Name(), free(filepath.Join(to, name), ".zip"))
}

// free returns a path that nothing has yet.
func free(base, ending string) string {
	for n := 1; ; n++ {
		at := base + ending
		if n > 1 {
			at = fmt.Sprintf("%s-%d%s", base, n, ending)
		}
		if _, err := os.Lstat(at); err != nil {
			return at
		}
	}
}

// Restore adds the world of a backup to an instance that is not running. If
// there is one in its place, replace moves that one to the trash. Otherwise both
// stay.
func Restore(ctx context.Context, d core.Dir, id string, b Backup, replace bool, j *Job) error {
	return addWorld(d, id, b.Folder, replace, func(to string) error {
		z, err := zip.OpenReader(b.Path)
		if err != nil {
			return fmt.Errorf(lang.T("the backup cannot be read: %w"), err)
		}
		defer z.Close()
		var files []*zip.File
		var total uint64
		for _, f := range z.File {
			name, ok := strings.CutPrefix(f.Name, b.inside)
			if !ok || name == "" || name == skipped {
				continue
			}
			if !allowed(strings.TrimSuffix(name, "/")) || !f.Mode().IsRegular() && !f.Mode().IsDir() {
				return fmt.Errorf(lang.T("the file wants to write to %q, which is not allowed"), name)
			}
			if total += f.UncompressedSize64; total > maxWorld || f.UncompressedSize64 > maxWorld {
				return errors.New(lang.T("the world in this file is too large"))
			}
			files = append(files, f)
		}
		j.Expect(int64(total))
		for _, f := range files {
			if err := unzip(ctx, f, filepath.Join(to, filepath.FromSlash(strings.TrimPrefix(f.Name, b.inside))), j); err != nil {
				return err
			}
		}
		return nil
	})
}

func unzip(ctx context.Context, f *zip.File, to string, j *Job) error {
	if f.Mode().IsDir() {
		return os.MkdirAll(to, 0o755)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	// Reading fails at the end if the checksum is wrong, or there is more than
	// the file says.
	_, err = io.Copy(out, &counted{ctx, in, j})
	if err := errors.Join(err, out.Close()); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf(lang.T("%s cannot be unpacked: %w"), path.Base(f.Name), err)
	}
	if f.Modified.IsZero() {
		return nil
	}
	return os.Chtimes(to, f.Modified, f.Modified) // it tells when the world was played
}

// CopyWorld adds a copy of a world to an instance, which may be the same one.
// Neither is running.
func CopyWorld(ctx context.Context, d core.Dir, id, folder, toID string, j *Job) error {
	from, err := worldFolder(d, id, folder)
	if err != nil {
		return err
	}
	j.Expect(core.Size(from))
	return addWorld(d, toID, folder, false, func(to string) error {
		return core.CopyFolder(ctx, from, to, func(size int64) error {
			j.Add(size)
			return ctx.Err()
		})
	})
}

// addWorld puts a world into an instance when it is complete.
func addWorld(d core.Dir, id, folder string, replace bool, fill func(to string) error) error {
	defer claim(d, id)()
	// What an interruption leaves here is removed at the next start.
	tmp, err := os.MkdirTemp(d.Instances(), ".new-world-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	made := filepath.Join(tmp, "world")
	if err := os.Mkdir(made, 0o755); err != nil {
		return err
	}
	if err := fill(made); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(d.InstanceDir(id), "instance.json")); err != nil {
		return errors.New(lang.T("the instance is not there any more"))
	}
	saves := filepath.Join(d.GameDir(id), "saves")
	if err := os.MkdirAll(saves, 0o755); err != nil {
		return err
	}
	to := filepath.Join(saves, folder)
	if !replace {
		return os.Rename(made, free(to, ""))
	}
	old := ""
	if _, err := os.Lstat(to); err == nil {
		if old, err = d.TrashWorld(id, folder); err != nil {
			return err
		}
	}
	if err := os.Rename(made, to); err != nil {
		if old != "" {
			err = errors.Join(err, os.Rename(old, to))
		}
		return err
	}
	return nil
}
