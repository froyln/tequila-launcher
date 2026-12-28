package core

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Loader is a mod loader.
type Loader string

const (
	Vanilla  Loader = "vanilla"
	Fabric   Loader = "fabric"
	Quilt    Loader = "quilt"
	Forge    Loader = "forge"
	NeoForge Loader = "neoforge"
)

// Loaders lists every loader in display order.
var Loaders = []Loader{Vanilla, Fabric, NeoForge, Forge, Quilt}

func (l Loader) String() string {
	switch l {
	case Vanilla:
		return "None"
	case Fabric:
		return "Fabric"
	case Quilt:
		return "Quilt"
	case Forge:
		return "Forge"
	case NeoForge:
		return "NeoForge"
	}
	return string(l)
}

const instanceFormat = 1

// Instance is one isolated Minecraft installation.
type Instance struct {
	// ID is the folder name. It is not stored, so folders can be renamed.
	ID string `json:"-"`

	Format      int       `json:"format"`
	Name        string    `json:"name"`
	GameVersion string    `json:"gameVersion"`
	Loader      Loader    `json:"loader"`
	MemoryMB    int       `json:"memoryMB"`
	Created     time.Time `json:"created"`

	// Scene and Seed choose the block world used as the instance's picture.
	Scene string `json:"scene"`
	Seed  uint32 `json:"seed"`
}

// InstanceDir returns the folder of an instance.
func (d Dir) InstanceDir(id string) string { return filepath.Join(d.Instances(), id) }

// GameDir returns the folder the game runs in: mods, configs and saves.
func (d Dir) GameDir(id string) string { return filepath.Join(d.InstanceDir(id), "minecraft") }

// CreateInstance stores a new instance and its empty game folder. It fills in
// the ID, format and creation time.
func (d Dir) CreateInstance(in Instance) (Instance, error) {
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case in.Name == "":
		return in, errors.New("the instance needs a name")
	case in.GameVersion == "":
		return in, errors.New("the instance needs a Minecraft version")
	case !slices.Contains(Loaders, in.Loader):
		return in, fmt.Errorf("unknown mod loader %q", in.Loader)
	case in.MemoryMB < MinMemory || in.MemoryMB > MaxMemory:
		return in, fmt.Errorf("memory must be between %d and %d MB", MinMemory, MaxMemory)
	}
	in.Format = instanceFormat
	in.Created = time.Now().UTC().Truncate(time.Second)

	if err := os.MkdirAll(d.Instances(), 0o755); err != nil {
		return in, err
	}
	// Assemble in a hidden folder, then rename, so a failure is never listed.
	tmp, err := os.MkdirTemp(d.Instances(), ".new-*")
	if err != nil {
		return in, err
	}
	defer os.RemoveAll(tmp) // no effect once renamed
	if err := os.Chmod(tmp, 0o755); err != nil {
		return in, err
	}
	for _, sub := range []string{"mods", "config", "saves", "resourcepacks", "shaderpacks"} {
		if err := os.MkdirAll(filepath.Join(tmp, "minecraft", sub), 0o755); err != nil {
			return in, err
		}
	}
	if err := WriteJSON(filepath.Join(tmp, "instance.json"), in); err != nil {
		return in, err
	}
	base := slug(in.Name)
	for n := 1; ; n++ {
		in.ID = base
		if n > 1 {
			in.ID = fmt.Sprintf("%s-%d", base, n)
		}
		// Rename may replace an empty folder on Unix, so check first.
		if _, err := os.Lstat(d.InstanceDir(in.ID)); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return in, err
		}
		return in, os.Rename(tmp, d.InstanceDir(in.ID))
	}
}

// ListInstances returns the instances sorted by name. Folders that cannot be
// read are left out and described in the error, so one damaged instance does
// not hide the others.
func (d Dir) ListInstances() ([]Instance, error) {
	entries, err := os.ReadDir(d.Instances())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Instance
	var errs []error
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		var in Instance
		err := ReadJSON(filepath.Join(d.InstanceDir(e.Name()), "instance.json"), &in)
		if err == nil && in.Format > instanceFormat {
			err = errors.New("it was made by a newer version of the launcher")
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("cannot read instance %q: %w", e.Name(), err))
			continue
		}
		in.ID = e.Name()
		list = append(list, in)
	}
	slices.SortFunc(list, func(a, b Instance) int {
		return cmp.Or(
			strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			strings.Compare(a.ID, b.ID))
	})
	return list, errors.Join(errs...)
}

// Contents counts an instance's enabled mods and its worlds.
func (d Dir) Contents(id string) (mods, worlds int) {
	// A folder that is missing or unreadable simply has nothing to count.
	files, _ := os.ReadDir(filepath.Join(d.GameDir(id), "mods"))
	for _, f := range files {
		if !f.IsDir() && strings.EqualFold(filepath.Ext(f.Name()), ".jar") {
			mods++
		}
	}
	saves, _ := os.ReadDir(filepath.Join(d.GameDir(id), "saves"))
	for _, s := range saves {
		if s.IsDir() {
			worlds++
		}
	}
	return mods, worlds
}

// DeleteInstance moves an instance to the trash folder and returns where it went.
func (d Dir) DeleteInstance(id string) (string, error) {
	// An ID is a single folder name. Anything else could leave the data folder.
	if id == "" || strings.HasPrefix(id, ".") || filepath.Base(id) != id || !filepath.IsLocal(id) {
		return "", fmt.Errorf("invalid instance ID %q", id)
	}
	if err := os.MkdirAll(d.Trash(), 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(d.Trash(), id+"-"+time.Now().Format("20060102-150405.000000"))
	return dst, os.Rename(d.InstanceDir(id), dst)
}

// slug turns a display name into a folder name that is valid on every system.
func slug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
		if b.Len() >= 48 {
			break
		}
	}
	s := strings.Trim(b.String(), "-")
	switch {
	case s == "":
		return "instance"
	case s == "con", s == "prn", s == "aux", s == "nul",
		len(s) == 4 && (strings.HasPrefix(s, "com") || strings.HasPrefix(s, "lpt")):
		return s + "-instance" // reserved by Windows
	}
	return s
}
