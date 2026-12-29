package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// Loader is a mod loader.
type Loader string

const (
	Vanilla  Loader = "vanilla"
	Fabric   Loader = "fabric"
	Quilt    Loader = "quilt"
	Forge    Loader = "forge"
	NeoForge Loader = "neoforge"
	// LiteLoader ended with Minecraft 1.12.2, and still has its players.
	LiteLoader Loader = "liteloader"
	// Ornithe is Fabric for versions up to 1.14.4, with mods of its own.
	Ornithe Loader = "ornithe"
	// LegacyFabric is Fabric for Minecraft 1.3 to 1.13.2.
	LegacyFabric Loader = "legacy-fabric"
	// Babric is Fabric for Minecraft Beta 1.7.3.
	Babric Loader = "babric"
	// Rift came before Fabric, for Minecraft 1.13.
	Rift Loader = "rift"
	// Cleanroom goes on with Forge for Minecraft 1.12.2, on a new Java.
	Cleanroom Loader = "cleanroom"
)

// Loaders lists every loader in display order.
var Loaders = []Loader{Vanilla, Fabric, NeoForge, Forge, Quilt, Cleanroom, LegacyFabric, Ornithe, Babric, Rift, LiteLoader}

func (l Loader) String() string {
	switch l {
	case Vanilla:
		return lang.T("None")
	case Fabric:
		return "Fabric"
	case Quilt:
		return "Quilt"
	case Forge:
		return "Forge"
	case NeoForge:
		return "NeoForge"
	case LiteLoader:
		return "LiteLoader"
	case Ornithe:
		return "Ornithe"
	case LegacyFabric:
		return "Legacy Fabric"
	case Babric:
		return "Babric"
	case Cleanroom:
		return "Cleanroom"
	case Rift:
		return "Rift"
	}
	return string(l)
}

// ModsFor is the loader that sites file the mods under. Cleanroom loads those
// of Forge.
func (l Loader) ModsFor() Loader {
	if l == Cleanroom {
		return Forge
	}
	return l
}

const instanceFormat = 1

// Instance is one isolated Minecraft installation.
type Instance struct {
	// ID is the folder name. It is not stored, so folders can be renamed.
	ID string `json:"-"`

	Format      int    `json:"format"`
	Name        string `json:"name"`
	GameVersion string `json:"gameVersion"`
	Loader      Loader `json:"loader"`
	// LoaderVersion is what the user chose, or else the best one, which is found
	// when the instance is played for the first time.
	LoaderVersion string `json:"loaderVersion,omitempty"`
	MemoryMB      int    `json:"memoryMB"`
	// Java is the user's own program or folder instead of the Java that Mojang
	// has for the version, and JavaOptions are more words for its command line.
	Java        string `json:"java,omitempty"`
	JavaOptions string `json:"javaOptions,omitempty"`
	// Width and Height are the size the window opens with. Zero leaves it to
	// the game.
	Width      int  `json:"width,omitempty"`
	Height     int  `json:"height,omitempty"`
	FullScreen bool `json:"fullScreen,omitempty"`

	Created time.Time `json:"created"`
	Played  time.Time `json:"played,omitzero"` // when it was last started
	// PlayedSeconds is how long it was played in total.
	PlayedSeconds int64 `json:"playedSeconds,omitempty"`
	// Accepted stands for the problems with its mods that the user has seen and
	// wants to play with all the same.
	Accepted string `json:"accepted,omitempty"`
	// Group is a heading to list the instance under. Empty means none.
	Group string `json:"group,omitempty"`

	// Scene and Seed choose the block world used as the instance's picture.
	Scene string `json:"scene"`
	Seed  uint32 `json:"seed"`
	// Picture is a file in the pictures folder to show instead of the world.
	Picture string `json:"picture,omitempty"`
}

// InstanceDir returns the folder of an instance.
func (d Dir) InstanceDir(id string) string { return filepath.Join(d.Instances(), id) }

// GameDir returns the folder the game runs in: mods, configs and saves.
func (d Dir) GameDir(id string) string { return filepath.Join(d.InstanceDir(id), "minecraft") }

// tidy cleans up the text fields and reports what is wrong with the rest.
func (in *Instance) tidy() error {
	in.Name, in.Group = strings.TrimSpace(in.Name), strings.TrimSpace(in.Group)
	in.Java, in.JavaOptions = strings.TrimSpace(in.Java), strings.TrimSpace(in.JavaOptions)
	switch {
	case in.Name == "":
		return errors.New(lang.T("the instance needs a name"))
	case in.GameVersion == "":
		return errors.New(lang.T("the instance needs a Minecraft version"))
	case !slices.Contains(Loaders, in.Loader):
		return fmt.Errorf(lang.T("unknown mod loader %q"), in.Loader)
	case in.MemoryMB < MinMemory || in.MemoryMB > MaxMemory:
		return fmt.Errorf(lang.T("memory must be between %d and %d MB"), MinMemory, MaxMemory)
	case (in.Width != 0 || in.Height != 0) && !WindowFits(in.Width, in.Height):
		return errors.New(lang.T("the window must be between 320 x 240 and 16384 x 16384"))
	}
	return nil
}

// WindowFits reports whether the game's window can have a size.
func WindowFits(width, height int) bool {
	return width >= 320 && height >= 240 && width <= 16384 && height <= 16384
}

// CreateInstance stores a new instance and its empty game folder. It fills in
// the ID, format and creation time.
func (d Dir) CreateInstance(in Instance) (Instance, error) {
	return d.BuildInstance(in, func(game string) error {
		for _, sub := range []string{"mods", "config", "saves", "resourcepacks", "shaderpacks"} {
			if err := os.MkdirAll(filepath.Join(game, sub), 0o755); err != nil {
				return err
			}
		}
		return nil
	})
}

// CopyInstance makes a second instance with the same settings and files. Folders
// that are links become real ones, so that both have worlds of their own.
func (d Dir) CopyInstance(ctx context.Context, in Instance) (Instance, error) {
	if err := checkID(in.ID); err != nil {
		return in, err
	}
	from := d.GameDir(in.ID)
	in.Name += lang.T(" copy")
	in.Played, in.PlayedSeconds = time.Time{}, 0
	records := []string{d.ContentFile(in.ID), d.PackFile(in.ID)}
	return d.BuildInstance(in, func(game string) error {
		for _, path := range records {
			data, err := os.ReadFile(path)
			if err == nil {
				err = WriteFile(filepath.Join(filepath.Dir(game), filepath.Base(path)), data)
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return CopyFolder(ctx, from, game, func(int64) error { return nil })
	})
}

// Leftovers removes what is left of instances whose creation was interrupted,
// of things that were being deleted, and shared files that nobody uses. It is for
// the start of the launcher, when none of that can be under way.
func (d Dir) Leftovers() {
	d.finishPurge()
	defer d.Collect()
	entries, _ := os.ReadDir(d.Instances()) // then there is nothing to remove
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".new-") {
			os.RemoveAll(filepath.Join(d.Instances(), e.Name()))
		}
	}
}

// BuildInstance stores an instance in a new folder. The game folder is made by
// the given function, and the folder around it is only listed when it is done.
func (d Dir) BuildInstance(in Instance, makeGame func(dir string) error) (Instance, error) {
	if err := in.tidy(); err != nil {
		return in, err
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
	if err := makeGame(filepath.Join(tmp, "minecraft")); err != nil {
		return in, err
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

// SaveInstance stores changes to an existing instance. Its folder keeps its
// name, so nothing that points there breaks.
func (d Dir) SaveInstance(in Instance) error {
	if err := checkID(in.ID); err != nil {
		return err
	}
	if err := in.tidy(); err != nil {
		return err
	}
	if _, err := os.Stat(d.InstanceDir(in.ID)); err != nil {
		return err
	}
	return WriteJSON(filepath.Join(d.InstanceDir(in.ID), "instance.json"), in)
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
			err = errors.New(lang.T("it was made by a newer version of the launcher"))
		}
		if err != nil {
			errs = append(errs, fmt.Errorf(lang.T("cannot read instance %q: %w"), e.Name(), err))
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

// ModFolders lists the folders below the one for mods that an instance loads
// mods from. The first is that folder itself, with an empty name.
func (d Dir) ModFolders(id string) []string {
	var in Instance
	// Without a description only the usual folder is sure.
	if ReadJSON(filepath.Join(d.InstanceDir(id), "instance.json"), &in) != nil {
		return []string{""}
	}
	return in.ModFolders()
}

// ModFolders is for an instance that is not in place yet.
func (in Instance) ModFolders() []string {
	var minor int
	fmt.Sscanf(in.GameVersion, "1.%d", &minor)
	// Forge gave this up with 1.13.
	if minor > 0 && minor < 13 && (in.Loader.ModsFor() == Forge || in.Loader == LiteLoader) && filepath.IsLocal(in.GameVersion) {
		return []string{"", in.GameVersion}
	}
	return []string{""}
}

// IsMod reports whether a file has the name of a mod that is turned on.
func IsMod(name string) bool {
	ext := filepath.Ext(name)
	return strings.EqualFold(ext, ".jar") || strings.EqualFold(ext, ".litemod")
}

// Contents counts an instance's enabled mods and its worlds.
func (d Dir) Contents(id string) (mods, worlds int) {
	// A folder that is missing or unreadable simply has nothing to count.
	for _, folder := range d.ModFolders(id) {
		files, _ := os.ReadDir(filepath.Join(d.GameDir(id), "mods", folder))
		for _, f := range files {
			if !f.IsDir() && IsMod(f.Name()) {
				mods++
			}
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

// ContentFile lists what the launcher has installed in an instance.
func (d Dir) ContentFile(id string) string { return filepath.Join(d.InstanceDir(id), "content.json") }

// PackFile tells which modpack an instance was made from.
func (d Dir) PackFile(id string) string { return filepath.Join(d.InstanceDir(id), "pack.json") }

// checkID makes sure an ID is a single folder name. Anything else could lead
// out of the data folder.
func checkID(id string) error {
	if id == "" || strings.HasPrefix(id, ".") || filepath.Base(id) != id || !filepath.IsLocal(id) {
		return fmt.Errorf(lang.T("invalid instance ID %q"), id)
	}
	return nil
}

// DeleteInstance moves an instance to the trash and returns where it went.
func (d Dir) DeleteInstance(id string) (string, error) {
	if err := checkID(id); err != nil {
		return "", err
	}
	return d.toTrash(d.InstanceDir(id))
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
