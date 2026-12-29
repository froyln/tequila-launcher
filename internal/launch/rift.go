package launch

import (
	"strings"

	"github.com/froyln/tequila-launcher/internal/core"
)

// rifts are the last builds of Rift, by version of Minecraft. The project ended
// in 2019 and its download site is gone, so the hashes are fixed. The one for
// 1.13 is from its releases, where 106 is already for 1.13.2 whatever its source
// says. That for 1.13.2 is from the fork that went on with it.
var rifts = map[string]struct {
	name, url, sha1 string
	size            int64
}{
	"1.13": {"org.dimdev:rift:1.0.4-105", "https://github.com/DimensionalDevelopment/Rift/releases/download/v1.0.4-105/Rift-1.0.4-105.jar",
		"0f84c50217505d3774a9ad4b0d25fdcbaa4282c2", 160915},
	"1.13.2": {"com.github.Chocohead:rift:d4cd7b00ba", "https://jitpack.io/com/github/Chocohead/rift/d4cd7b00ba/rift-d4cd7b00ba.jar",
		"5ff5d5e7d3e85399441228cae489bf23f4046c1b", 158673},
}

// rift returns what Rift adds to a version, and its own version.
func rift(game string) (version, string, error) {
	if err := Supports(core.Rift, game); err != nil {
		return version{}, "", err
	}
	r := rifts[game]
	jar := func(name, url, sha1 string, size int64) library {
		path, err := mavenPath(name)
		if err != nil {
			panic(err) // the names are all in this file
		}
		return library{Name: name, Downloads: &downloads{Artifact: &remote{Path: path, URL: url, SHA1: sha1, Size: size}}}
	}
	const central = "https://repo1.maven.org/maven2/"
	v := version{MainClass: "net.minecraft.launchwrapper.Launch", Libraries: []library{
		jar(r.name, r.url, r.sha1, r.size),
		// Rift needs its own Mixin, which can change constructors. Several
		// people have kept the same file. This is one of their copies.
		jar("org.dimdev:mixin:0.7.11-SNAPSHOT",
			"https://raw.githubusercontent.com/Fallen-Breath/rift-libs/d33517db521f037c98d8cf1e4229405262e6412a/org/dimdev/mixin/0.7.11-SNAPSHOT/mixin-0.7.11-SNAPSHOT.jar",
			"81814a44fbd03bff4dd3efd08b2791a47ba7191b", 956423),
		{Name: "org.ow2.asm:asm:6.2", URL: central, SHA1: "1b6c4ff09ce03f3052429139c2a68e295cae6604"},
		{Name: "org.ow2.asm:asm-commons:6.2", URL: central, SHA1: "f0df1c69e34a0463679d7c8db36ddb4312836e76"},
		{Name: "org.ow2.asm:asm-tree:6.2", URL: central, SHA1: "61570e046111559f38d4e0e580c005f75988c0a6"},
		{Name: "net.minecraft:launchwrapper:1.12", SHA1: "111e7bea9c968cdb3d06ef4632bf7ff0824d0f36"},
	}}
	v.Arguments.Game = []argument{{Value: []string{"--tweakClass", "org.dimdev.riftloader.launch.RiftLoaderClientTweaker"}}}
	return v, r.name[strings.LastIndex(r.name, ":")+1:], nil
}
