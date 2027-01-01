package launch

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// liteLoaders are the last builds of LiteLoader, by version of Minecraft. The
// project has ended and its download site is broken, so the files come from its
// author's Maven repository. Files can still change there. Hence only the
// versions are here whose file is the same as in a second collection, and the
// hashes are fixed.
var liteLoaders = map[string]struct {
	build, sha1 string
	size        int64
	asm         string
}{
	"1.12.2": {"20171128.144431-4", "d71bcab251d1b36e4827c8f7e7499596a1bd7c62", 1680383, "5.2"},
	"1.12.1": {"20170904.174937-3", "e4a4ca371083391192d5a2dc6b97d0a2996e083c", 1687807, "5.0.3"},
	"1.12":   {"20170904.174625-9", "58453a5f375b0e3efe19125e73014145673eca80", 1687699, "5.0.3"},
	"1.11.2": {"20170904.174310-11", "c76c4c716c8f727267f68f2dc4361fb580aaf9e6", 1685422, "5.0.3"},
	"1.11":   {"20170814.110841-8", "8e89317041dd55feba1dadbd3e84f3940113fc68", 1577336, "5.0.3"},
	"1.10":   {"20160728.094226-5", "8d91cbf433f08dc20bd54ac61bfeb523eb5522ba", 1397049, "5.0.3"},
}

// asmHashes are for the versions of ASM that LiteLoader uses.
var asmHashes = map[string]string{"5.2": "2ea49e08b876bbd33e0a7ce75c8f371d29e1f10a", "5.0.3": "4333508b8dd8ee72aa4e39afa713b3a74579b773"}

// gamesOf lists the versions of Minecraft that a loader is made for, oldest
// first, if they are known without asking its site.
func gamesOf(l core.Loader) []string {
	switch l {
	case core.Babric:
		return []string{"b1.7.3"}
	case core.Cleanroom:
		return []string{"1.12.2"}
	case core.LiteLoader:
		return slices.SortedFunc(maps.Keys(liteLoaders), content.CompareGames)
	case core.Rift:
		return slices.SortedFunc(maps.Keys(rifts), content.CompareGames)
	}
	return nil
}

// GameFor is the version of Minecraft to use with a loader: the given one, or
// the newest that the loader is made for.
func GameFor(l core.Loader, game string) string {
	if Supports(l, game) == nil {
		return game
	}
	games := gamesOf(l)
	return games[len(games)-1]
}

// Supports tells whether a loader can be used with a version of Minecraft, as
// far as that is known without asking its site.
func Supports(l core.Loader, game string) error {
	games := gamesOf(l)
	if games == nil || slices.Contains(games, game) {
		return nil
	}
	last := len(games) - 1
	if last == 0 {
		return fmt.Errorf(lang.T("%s is only for Minecraft %s. Choose that version or another mod loader"), l, games[0])
	}
	return fmt.Errorf(lang.T("%s is only for Minecraft %s and %s. Choose one of them or another mod loader"), l, strings.Join(games[:last], ", "), games[last])
}

// Asks reports whether only the site of a loader knows its versions of Minecraft.
func Asks(l core.Loader) bool { return l != core.Vanilla && gamesOf(l) == nil }

// Fixed reports whether a loader has a single version for each of the game.
func Fixed(l core.Loader) bool { return l == core.LiteLoader || l == core.Rift }

// liteLoader returns what LiteLoader adds to a version, and its own version.
func liteLoader(game string) (version, string, error) {
	if err := Supports(core.LiteLoader, game); err != nil {
		return version{}, "", err
	}
	l, number := liteLoaders[game], game+"-SNAPSHOT"
	const folder = "com/mumfrey/liteloader/"
	jar := library{Name: "com.mumfrey:liteloader:" + number}
	jar.Downloads = &downloads{Artifact: &remote{
		Path: folder + number + "/liteloader-" + number + ".jar",
		URL:  "https://repo.mumfrey.com/content/repositories/snapshots/" + folder + number + "/liteloader-" + game + "-" + l.build + "-release.jar",
		SHA1: l.sha1, Size: l.size,
	}}
	v := version{MainClass: "net.minecraft.launchwrapper.Launch", Libraries: []library{
		jar,
		{Name: "net.minecraft:launchwrapper:1.12", SHA1: "111e7bea9c968cdb3d06ef4632bf7ff0824d0f36"},
		{Name: "org.ow2.asm:asm-all:" + l.asm, URL: "https://repo1.maven.org/maven2/", SHA1: asmHashes[l.asm]},
	}}
	v.Arguments.Game = []argument{{Value: []string{"--tweakClass", "com.mumfrey.liteloader.launch.LiteLoaderTweaker"}}}
	return v, number, nil
}
