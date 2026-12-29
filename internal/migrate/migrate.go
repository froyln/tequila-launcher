// Package migrate finds the instances of Prism Launcher, MultiMC and the Modrinth
// App, and copies them. It never writes to their folders.
package migrate

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/launch"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// Old is an instance of another launcher.
type Old struct {
	Launcher string
	In       core.Instance // what it becomes. It has no ID yet
	Lacks    []string      // what it uses and Tequila cannot start
	game     string        // folder
}

// Places are where the launchers keep their data unless told otherwise.
func Places() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var base string
	var more []string
	switch runtime.GOOS {
	case "windows":
		base = os.Getenv("APPDATA")
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support")
		more = []string{"/Applications/MultiMC.app/Data"}
	default:
		base = cmp.Or(os.Getenv("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
		more = []string{filepath.Join(home, ".var", "app", "org.prismlauncher.PrismLauncher", "data", "PrismLauncher"),
			filepath.Join(home, ".var", "app", "com.modrinth.ModrinthApp", "data", "ModrinthApp")}
	}
	if base == "" {
		return more
	}
	for _, name := range []string{"MultiMC", "multimc", "PolyMC", "ModrinthApp", "PrismLauncher"} {
		more = append([]string{filepath.Join(base, name)}, more...)
	}
	return more
}

var launchers = [][2]string{{"prismlauncher.cfg", "Prism Launcher"}, {"polymc.cfg", "PolyMC"}, {"multimc.cfg", "MultiMC"}}

// Find lists the instances in some folders, the last played first. A folder can
// be that of a launcher, that with its instances, or a single instance. What
// cannot be read is left out.
func Find(folders []string) []Old {
	var list []Old
	var seen []os.FileInfo
	keep := func(o Old) {
		info, err := os.Stat(o.game)
		if err != nil || slices.ContainsFunc(seen, func(o os.FileInfo) bool { return os.SameFile(o, info) }) {
			return
		}
		seen, list = append(seen, info), append(list, o)
	}
	add := func(launcher, dir, id string, groups map[string]string) {
		if o, ok := read(dir); ok {
			o.Launcher, o.In.Group = launcher, groups[id]
			keep(o)
		}
	}
	for _, folder := range folders {
		// The folder of the Modrinth App, that with its instances, or one of them.
		for _, root := range []string{folder, filepath.Dir(folder), filepath.Dir(filepath.Dir(folder))} {
			found, err := modrinth(root)
			for _, o := range found {
				if root == folder || o.game == folder || filepath.Dir(o.game) == folder {
					keep(o)
				}
			}
			if err == nil {
				break
			}
		}
		launcher, instances := settings(folder)
		if launcher == "" {
			launcher, _ = settings(filepath.Dir(folder)) // it is the one with the instances
		}
		add(launcher, folder, filepath.Base(folder), nil)
		groups := groupsOf(instances)
		entries, _ := os.ReadDir(instances)
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), ".") {
				add(launcher, filepath.Join(instances, e.Name()), e.Name(), groups)
			}
		}
	}
	slices.SortStableFunc(list, func(a, b Old) int { return b.In.Played.Compare(a.In.Played) })
	return list
}

// settings tells whose folder it is and where its instances are.
func settings(folder string) (launcher, instances string) {
	for _, l := range launchers {
		if cfg, err := readINI(filepath.Join(folder, l[0])); err == nil {
			at := cmp.Or(cfg["InstanceDir"], "instances")
			if !filepath.IsAbs(at) {
				at = filepath.Join(folder, at)
			}
			return l[1], at
		}
	}
	if at := filepath.Join(folder, "instances"); isDir(at) {
		return "", at
	}
	return "", folder
}

func isDir(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.IsDir()
}

// groupsOf returns the group of each instance that is in one.
func groupsOf(instances string) map[string]string {
	var file struct {
		Groups map[string]struct{ Instances []string }
	}
	groups := map[string]string{}
	if core.ReadJSON(filepath.Join(instances, "instgroups.json"), &file) == nil {
		for name, g := range file.Groups {
			for _, id := range g.Instances {
				groups[id] = name
			}
		}
	}
	return groups
}

// parts of an instance that have a loader's name here. Those that only help
// others have none.
var parts = map[string]core.Loader{
	"net.fabricmc.fabric-loader": core.Fabric, "org.quiltmc.quilt-loader": core.Quilt,
	"net.minecraftforge": core.Forge, "net.neoforged": core.NeoForge,
	"org.lwjgl": "", "org.lwjgl3": "", "net.fabricmc.intermediary": "", "org.quiltmc.hashed": "",
	"net.ornithemc.flap": "", // comes with Ornithe
}

func read(dir string) (o Old, ok bool) {
	cfg, err := readINI(filepath.Join(dir, "instance.cfg"))
	if err != nil {
		return o, false
	}
	var pack struct {
		Components []struct {
			UID, Version, CachedVersion, CachedName string
			Disabled, DependencyOnly                bool
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "mmc-pack.json"))
	if err != nil || json.Unmarshal(data, &pack) != nil {
		return o, false
	}
	o.In = core.Instance{Name: tidyName(cmp.Or(cfg["name"], filepath.Base(dir))), Loader: core.Vanilla}
	alone, names := core.Loader(""), ""
	for _, c := range pack.Components {
		version := cmp.Or(c.Version, c.CachedVersion)
		loader, known := parts[c.UID]
		switch {
		case c.Disabled:
		case c.UID == "net.minecraft":
			o.In.GameVersion = version
		case loader != "":
			o.In.Loader, o.In.LoaderVersion = loader, version
		case c.UID == "com.mumfrey.liteloader":
			alone = core.LiteLoader
		case c.UID == "org.dimdev.rift": // as its guide says to call it
			alone = core.Rift
		case c.UID == "net.fabricmc.intermediary":
			names = library(dir, c.UID)
		case !known && !c.DependencyOnly && !ornitheOwn(dir, c.UID):
			o.Lacks = append(o.Lacks, cmp.Or(c.CachedName, c.UID))
		}
	}
	if strings.HasPrefix(names, "net.ornithemc:") && (o.In.Loader == core.Fabric || o.In.Loader == core.Quilt) {
		if o.In.Loader == core.Quilt { // it can be used with either, and here with Fabric's
			o.Lacks, o.In.LoaderVersion = append(o.Lacks, lang.T("Quilt mods next to Ornithe")), ""
		}
		o.In.Loader = core.Ornithe
	}
	if strings.HasPrefix(names, "net.legacyfabric:") && o.In.Loader == core.Fabric {
		o.In.Loader = core.LegacyFabric
	}
	if strings.HasPrefix(names, "babric:") && o.In.Loader == core.Fabric {
		o.In.Loader = core.Babric
	}
	if o.In.Loader == core.Forge && slices.ContainsFunc(patch(dir, "net.minecraftforge"), func(l struct{ Name, URL string }) bool {
		return strings.HasPrefix(l.Name, "com.cleanroommc:cleanroom:")
	}) {
		o.In.Loader = core.Cleanroom
	}
	switch {
	case alone == "":
	case o.In.Loader == core.Vanilla && launch.Supports(alone, o.In.GameVersion) == nil:
		o.In.Loader = alone
	default: // it is next to Forge, or for a version without a safe download
		o.Lacks = append(o.Lacks, alone.String())
	}
	for _, name := range []string{"minecraft", ".minecraft"} { // Prism prefers the first
		if o.game == "" && isDir(filepath.Join(dir, name)) {
			o.game = filepath.Join(dir, name)
		}
	}
	if o.In.GameVersion == "" || o.game == "" {
		return o, false
	}
	if mb, err := strconv.Atoi(cfg["MaxMemAlloc"]); err == nil && cfg["OverrideMemory"] == "true" {
		o.In.MemoryMB = memoryOf(int64(mb))
	}
	// Older ones have one switch for all of Java's settings.
	if cfg["OverrideJavaArgs"] == "true" || cfg["OverrideJava"] == "true" {
		o.In.JavaOptions = strings.TrimSpace(cfg["JvmArgs"])
	}
	if cfg["OverrideWindow"] == "true" {
		w, _ := strconv.Atoi(cfg["MinecraftWinWidth"])
		h, _ := strconv.Atoi(cfg["MinecraftWinHeight"])
		if core.WindowFits(w, h) {
			o.In.Width, o.In.Height = w, h
		}
	}
	if ms, err := strconv.ParseInt(cfg["lastLaunchTime"], 10, 64); err == nil && ms > 0 {
		o.In.Played = time.UnixMilli(ms).UTC().Truncate(time.Second)
	}
	if n, err := strconv.ParseInt(cfg["totalTimePlayed"], 10, 64); err == nil && n > 0 {
		o.In.PlayedSeconds = n
	}
	return o, true
}

// patch reads what Prism adds to a part of an instance.
func patch(dir, uid string) (libraries []struct{ Name, URL string }) {
	var file struct {
		Libraries []struct{ Name, URL string }
	}
	if filepath.Base(uid) != uid || core.ReadJSON(filepath.Join(dir, "patches", uid+".json"), &file) != nil {
		return nil
	}
	return file.Libraries
}

// library returns the name of the library that a part of an instance is
// replaced with, if any.
func library(dir, uid string) string {
	if l := patch(dir, uid); len(l) > 0 {
		return l[0].Name
	}
	return ""
}

// ornitheOwn reports whether a part is one of the newer libraries that the
// installer of Ornithe adds. They come with it here, too.
func ornitheOwn(dir, uid string) bool {
	l := patch(dir, uid)
	return strings.HasPrefix(library(dir, "net.fabricmc.intermediary"), "net.ornithemc:") && len(l) == 1 &&
		(strings.HasPrefix(l[0].URL, "https://libraries.minecraft.net/") || strings.HasPrefix(l[0].URL, "https://maven.ornithemc.net/"))
}

func tidyName(name string) string { return strings.Join(strings.Fields(name), " ") }

// memoryOf keeps an amount within what is allowed here.
func memoryOf(mb int64) int {
	return int(min(max(mb, core.MinMemory), int64(core.MemoryLimit())))
}

// readINI reads the general settings of a file that Qt has written.
func readINI(name string) (map[string]string, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out, general := map[string]string{}, true
	lines := bufio.NewScanner(io.LimitReader(f, 4<<20))
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			general = line == "[General]"
			continue
		}
		if key, value, ok := strings.Cut(line, "="); ok && general {
			out[strings.TrimSpace(key)] = unquote(strings.TrimSpace(value))
		}
	}
	return out, lines.Err()
}

// unquote undoes how Qt writes special characters.
func unquote(s string) string {
	if len(s) > 1 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n', 't', 'r':
			b.WriteByte(' ')
		case 'x':
			end := i + 1
			for end < len(s) && end < i+5 && strings.IndexByte("0123456789abcdefABCDEF", s[end]) >= 0 {
				end++
			}
			n, _ := strconv.ParseUint(s[i+1:end], 16, 32)
			b.WriteRune(rune(n))
			i = end - 1
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// Size adds up the files that would be copied.
func (o Old) Size(ctx context.Context) (n int64, err error) {
	err = core.Walk(ctx, o.game, func(_, _ string, info os.FileInfo) error {
		if !info.IsDir() {
			n += info.Size()
		}
		return nil
	})
	return n, err
}

// reserve is what a copy leaves free on the disk.
const reserve = 1 << 30

var freeBytes = core.FreeBytes

// Copy makes an instance of the old one. The site is asked what its mods are,
// so that they can be updated.
func Copy(ctx context.Context, d core.Dir, o Old, site mods.Describer, memoryMB int, j *mods.Job) (core.Instance, error) {
	in := o.In
	in.MemoryMB = cmp.Or(in.MemoryMB, memoryMB)
	in, err := d.BuildInstance(in, func(game string) error {
		err := core.CopyFolder(ctx, o.game, game, func(size int64) error {
			// Many file systems copy without using space, so only the disk
			// itself can tell.
			if free := freeBytes(game); free >= 0 && free < reserve {
				return errors.New(lang.T("the disk is almost full"))
			}
			j.Add(size)
			return nil
		})
		if err != nil {
			return fmt.Errorf(lang.T("%s was not copied: %w"), in.Name, err)
		}
		items, err := mods.Identify(ctx, site, in, game)
		if err != nil {
			return err
		}
		return core.WriteJSON(filepath.Join(filepath.Dir(game), "content.json"), items)
	})
	if err == nil {
		_, _ = mods.Share(ctx, d, in.ID, new(mods.Job)) // only saves space
	}
	return in, err
}
