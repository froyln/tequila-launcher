package mods

import (
	"archive/zip"
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// Problem is a reason why the game may not start, or go without a mod.
type Problem struct {
	Item Item // which it is about, or none if it is about the whole instance
	Text string
	// Missing is the name of a mod to get, and Page where it is if the sites
	// that can be searched do not have it.
	Missing, Page string

	key string // the same in all languages
}

// Check reads the mods of an instance and tells which do not go together. It
// only tells what is certain, as a wrong warning is worse than none: the game
// has the last word in any case.
func Check(ctx context.Context, d core.Dir, in core.Instance) ([]Problem, error) {
	wanted := descriptions(in)
	if len(wanted) == 0 {
		return nil, nil
	}
	list, err := List(d, in.ID)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(i Item) bool { return i.Kind != content.Mod || !strings.EqualFold(filepath.Ext(i.File), ".jar") })
	files := make([]manifest, len(list))
	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, it := range list {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() == nil {
				files[i] = manifestOf(it.path(d, in.ID), wanted)
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Players can tell Fabric to overlook what mods say about each other.
	_, err = os.Lstat(filepath.Join(d.GameDir(in.ID), "config", "fabric_loader_dependencies.json"))
	return compare(in, list, files, err == nil), nil
}

type readFile struct {
	size, changed int64
	wanted        string
	manifest      manifest
}

// manifests has what was read already, by path, as it is asked for each time
// the game starts.
var manifests sync.Map

func manifestOf(name string, wanted []string) manifest {
	info, err := os.Stat(name)
	if err != nil {
		return manifest{}
	}
	now := readFile{size: info.Size(), changed: info.ModTime().UnixNano(), wanted: strings.Join(wanted, " ")}
	if v, ok := manifests.Load(name); ok {
		if old := v.(readFile); old.size == now.size && old.changed == now.changed && old.wanted == now.wanted {
			return old.manifest
		}
	}
	z, err := zip.OpenReader(name)
	if err != nil {
		return manifest{}
	}
	defer z.Close()
	now.manifest = readManifest(&z.Reader, wanted, 3)
	manifests.Store(name, now)
	return now.manifest
}

// descriptions are the files in which the loader of an instance looks for mods,
// best first.
func descriptions(in core.Instance) []string {
	newer := func(version string) bool { return content.CompareGames(in.GameVersion, version) >= 0 }
	switch in.Loader {
	case core.Fabric, core.LegacyFabric, core.Ornithe, core.Babric:
		return []string{fabricFile}
	case core.Quilt:
		return []string{quiltFile, fabricFile}
	case core.Cleanroom:
		return []string{oldForgeFile}
	case core.Rift:
		return []string{riftFile}
	case core.Forge:
		if newer("1.13") {
			return []string{forgeFile}
		}
		return []string{oldForgeFile}
	case core.NeoForge:
		if newer("1.20.5") {
			return []string{neoFile}
		}
		return []string{neoFile, forgeFile}
	}
	return nil // LiteLoader's mods say nothing about each other
}

// platform is what is there without any mods, with its version if that is
// known.
func platform(in core.Instance) map[string]string {
	game := in.GameVersion
	if strings.Trim(game, "0123456789.") != "" {
		game = "" // each loader has its own names for snapshots
	}
	// The full version of Forge begins with that of the game, which mods leave out.
	in.LoaderVersion = strings.TrimPrefix(in.LoaderVersion, in.GameVersion+"-")
	p := map[string]string{"minecraft": game, "java": ""}
	switch in.Loader {
	case core.Fabric, core.LegacyFabric, core.Ornithe, core.Babric:
		p["fabricloader"], p["mixinextras"] = in.LoaderVersion, ""
	case core.Quilt:
		p["quilt_loader"], p["fabricloader"], p["mixinextras"] = in.LoaderVersion, "", ""
	case core.Forge:
		p["forge"] = in.LoaderVersion
	case core.NeoForge:
		p["neoforge"] = in.LoaderVersion
		if in.GameVersion == "1.20.1" { // it had just left Forge
			p["forge"] = in.LoaderVersion
		}
	}
	return p
}

// loaderIDs are the loaders as mods name them.
var loaderIDs = map[string]string{"fabricloader": "Fabric", "quilt_loader": "Quilt", "forge": "Forge", "neoforge": "NeoForge"}

func compare(in core.Instance, list []Item, files []manifest, trusting bool) (problems []Problem) {
	type copy struct {
		modInfo
		file int
	}
	there, off := map[string][]copy{}, map[string][]copy{} // by ID
	for i, f := range files {
		to := there
		if list[i].Off {
			to = off
		}
		for _, m := range slices.Concat(f.mods, f.inside) {
			for _, id := range append([]string{m.id}, m.also...) {
				to[id] = append(to[id], copy{m, i})
			}
		}
	}
	name := func(i int) string {
		if list[i].Title == "" && len(files[i].mods) > 0 {
			return files[i].mods[0].title()
		}
		return list[i].Name()
	}
	base := platform(in)
	// Connector lets Forge and NeoForge load mods for Fabric.
	connected := len(there["connector"])+len(there["connectormod"]) > 0
	told := map[string]bool{}
	for i, f := range files {
		if list[i].Off {
			continue
		}
		tell := func(text, missing string, about ...string) {
			if !told[text] {
				told[text] = true
				problems = append(problems, Problem{Item: list[i], Text: text, Missing: missing, key: strings.Join(append(about, name(i)), "\t")})
			}
		}
		wrong := func(loader string) {
			tell(lang.T("%s is for %s, and this instance has %s.", name(i), loader, in.Loader.String()), "", "loader", string(in.Loader))
		}
		if len(f.mods) == 0 {
			// Those for servers have a description that was understood.
			if len(f.loaders) > 0 && !slices.ContainsFunc(f.loaders, func(l string) bool { return loads(in, l) }) && !(connected && slices.Contains(f.loaders, "Fabric")) {
				wrong(listNames(f.loaders))
			}
			continue
		}
		for _, m := range f.mods {
			var twins []string
			for j, other := range files {
				if j != i && !list[j].Off && slices.ContainsFunc(other.mods, func(o modInfo) bool { return o.id == m.id }) {
					if j < i {
						twins = nil
						break // it was told there
					}
					twins = append(twins, filepath.Base(list[j].File))
				}
			}
			if len(twins) > 0 {
				tell(lang.T("%s is there more than once: %s. Keep only one of them.", name(i), listNames(append([]string{filepath.Base(list[i].File)}, twins...))), "", append(twins, "twice")...)
			}
			// If another mod has the same ID or stands in for this one, as newer
			// versions of Sodium do for Indium, Fabric loads one of the two and
			// leaves out the other with what it needs.
			replaced := slices.ContainsFunc(there[m.id], func(c copy) bool { return c.file != i })
			if trusting || replaced {
				continue
			}
			if at := slices.IndexFunc(m.needs, func(n modNeed) bool { return n.id == "minecraft" }); at >= 0 {
				if n := m.needs[at]; !n.breaks && n.fits(base["minecraft"]) == no {
					tell(lang.T("%s is not made for Minecraft %s.", name(i), in.GameVersion), "", "game", in.GameVersion)
					continue // the rest would only repeat it
				}
			}
			needs := slices.SortedFunc(slices.Values(m.needs), func(a, b modNeed) int { return strings.Compare(a.id, b.id) })
			for _, n := range needs {
				version, builtIn := base[n.id]
				if n.id == "minecraft" && !n.breaks {
					continue
				}
				if builtIn {
					fit := n.fits(version)
					if version == "" || !n.breaks && fit != no || n.breaks && (fit != yes || len(n.want) == 0) {
						continue
					}
					what := "Minecraft"
					if n.id != "minecraft" {
						what = in.Loader.String()
					}
					if n.breaks {
						tell(lang.T("%s does not work with %s %s.", name(i), what, version), "", "breaks", n.id, version)
					} else {
						tell(lang.T("%s needs %s %s, and this instance has %s.", name(i), what, readable(n.want), version), "", "needs", n.id, version, fmt.Sprint(n.want))
					}
					continue
				}
				have := there[n.id]
				if n.breaks {
					// The loader takes one of them, so all have to be bad.
					if len(have) > 0 && !slices.ContainsFunc(have, func(c copy) bool { return c.file == i || n.fits(c.version) != yes }) {
						tell(lang.T("%s does not work with %s.", name(i), strings.TrimSpace(cmp.Or(have[0].name, name(have[0].file))+" "+have[0].version)), "", "breaks", n.id, have[0].version)
					}
					continue
				}
				switch {
				case len(have) > 0:
					if !slices.ContainsFunc(have, func(c copy) bool { return n.fits(c.version) != no }) {
						tell(lang.T("%s needs %s %s, and %s is installed.", name(i), have[0].title(), readable(n.want), have[0].version), "", "needs", n.id, have[0].version, fmt.Sprint(n.want))
					}
				case n.free:
				case loaderIDs[n.id] != "":
					wrong(loaderIDs[n.id])
				case len(off[n.id]) > 0:
					tell(lang.T("%s needs %s, which is turned off.", name(i), name(off[n.id][0].file)), "", "off", n.id)
				default:
					tell(lang.T("%s needs %s, which is not installed.", name(i), known(n.id)), known(n.id), "missing", n.id)
				}
			}
		}
	}
	if in.Loader == core.Cleanroom && slices.ContainsFunc(list, func(i Item) bool { return !i.Off }) {
		// Cleanroom shows a warning of its own in the game without these.
		for _, m := range []Problem{{Missing: "Fugue"}, {Missing: "Scalar", Page: "https://www.curseforge.com/minecraft/mc-mods/scalar-legacy"}} {
			if len(there[strings.ToLower(m.Missing)]) == 0 {
				m.Text = lang.T("Cleanroom asks for %s, as some older mods crash without it.", m.Missing)
				m.key = "asks\t" + m.Missing
				problems = append(problems, m)
			}
		}
	}
	return problems
}

// loads reports whether an instance can load what is for a loader.
func loads(in core.Instance, loader string) bool {
	switch in.Loader {
	case core.Fabric, core.LegacyFabric, core.Ornithe, core.Babric:
		return loader == "Fabric"
	case core.Quilt:
		return loader == "Quilt" || loader == "Fabric"
	case core.NeoForge:
		return loader == "NeoForge" || loader == "Forge" && content.CompareGames(in.GameVersion, "1.20.5") < 0
	}
	return loader == in.Loader.ModsFor().String()
}

// titles are those of common mods whose ID is not what their page is called.
var titles = map[string]string{
	"architectury": "Architectury API", "cloth-config": "Cloth Config API", "cloth-config2": "Cloth Config API", "cloth_config": "Cloth Config API",
	"curios": "Curios API", "fabric": "Fabric API", "fabric-api": "Fabric API", "fabric-language-kotlin": "Fabric Language Kotlin",
	"forgeconfigapiport": "Forge Config API Port", "fzzy_config": "Fzzy Config", "gcapi3": "Glass Config API", "geckolib": "GeckoLib", "geckolib3": "GeckoLib",
	"kotlinforforge": "Kotlin for Forge", "libraryferret": "Library Ferret", "malilib": "MaLiLib", "midnightlib": "MidnightLib", "moonlight": "Moonlight Lib",
	"owo": "owo-lib", "placeholder-api": "Text Placeholder API", "playeranimator": "playerAnimator", "puzzleslib": "Puzzles Lib",
	"resourcefulconfig": "Resourceful Config", "resourcefullib": "Resourceful Lib", "roughlyenoughitems": "Roughly Enough Items", "stationapi": "StationAPI",
	"supermartijn642configlib": "SuperMartijn642's Config Lib", "supermartijn642corelib": "SuperMartijn642's Core Lib",
	"yet_another_config_lib": "YetAnotherConfigLib", "yet_another_config_lib_v3": "YetAnotherConfigLib", "yungsapi": "YUNG's API",
}

// known is the name of a mod that is missing. Only its ID is known then.
func known(id string) string {
	switch {
	case titles[id] != "":
		return titles[id]
	case strings.HasPrefix(id, "fabric-") && strings.Contains(id, "-v"):
		return "Fabric API"
	case strings.HasPrefix(id, "cardinal-components-"):
		return "Cardinal Components API"
	}
	return id
}

func listNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return lang.T("%s and %s", strings.Join(names[:len(names)-1], ", "), names[len(names)-1])
}

// ProblemsKey is the same for the same problems, whatever their order and the
// language.
func ProblemsKey(list []Problem) string {
	keys := map[string]bool{}
	for _, p := range list {
		keys[p.key] = true
	}
	sum := sha1.Sum([]byte(strings.Join(slices.Sorted(maps.Keys(keys)), "\n")))
	return hex.EncodeToString(sum[:8])
}
