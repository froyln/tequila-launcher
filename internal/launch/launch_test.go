package launch

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/froyln/tequila-launcher/internal/core"
)

func TestMavenPath(t *testing.T) {
	for name, want := range map[string]string{
		"org.ow2.asm:asm:9.6":                  "org/ow2/asm/asm/9.6/asm-9.6.jar",
		"net.neoforged:neoforge:21.1.1:client": "net/neoforged/neoforge/21.1.1/neoforge-21.1.1-client.jar",
		"de.oceanlabs.mcp:mcp_config:1.20@zip": "de/oceanlabs/mcp/mcp_config/1.20/mcp_config-1.20.zip",
		"net.minecraft:client:1.20:maps@txt":   "net/minecraft/client/1.20/client-1.20-maps.txt",
	} {
		if got, err := mavenPath(name); err != nil || filepath.ToSlash(got) != want {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
	for _, name := range []string{"", "one", "a:b", "../../x:y:1", "a:..:..", "a:b:../../../../c"} {
		if got, err := mavenPath(name); err == nil && !filepath.IsLocal(got) {
			t.Errorf("%q leaves the folder: %q", name, got)
		}
	}
}

func TestRules(t *testing.T) {
	other := "windows"
	if system() == other {
		other = "linux"
	}
	for text, want := range map[string]bool{
		`[]`:                   true,
		`[{"action":"allow"}]`: true,
		`[{"action":"allow","os":{"name":"` + system() + `"}}]`:                       true,
		`[{"action":"allow","os":{"name":"` + other + `"}}]`:                          false,
		`[{"action":"allow"},{"action":"disallow","os":{"name":"` + system() + `"}}]`: false,
		`[{"action":"allow","features":{"is_demo_user":true}}]`:                       true,
		`[{"action":"allow","features":{"has_custom_resolution":true}}]`:              false,
	} {
		var rules []rule
		if err := json.Unmarshal([]byte(text), &rules); err != nil {
			t.Fatal(err)
		}
		if got := allowed(rules, map[string]bool{"is_demo_user": true}); got != want {
			t.Errorf("%s: got %v", text, got)
		}
	}
}

func TestLoaderVersions(t *testing.T) {
	for game, want := range map[string]string{
		"1.21": "21.0.", "1.21.11": "21.11.", "26.4": "26.4.0.", "26.4.1": "26.4.1.", "1.20.1": "1.20.1-",
	} {
		if _, got := neoForgeFor(game); got != want {
			t.Errorf("%s: got %q", game, got)
		}
	}
	for _, number := range []string{"47.2.0", "1.20.1-47.2.0", "1.20.1-47.2.0-1.20.1"} {
		if got := ShortNumber("1.20.1", number); got != "47.2.0" {
			t.Errorf("%s: got %q", number, got)
		}
	}
	if got := highest([]string{"21.1.9", "21.1.10", "21.1.11-beta", "21.1.2"}); got != "21.1.10" {
		t.Errorf("got %q", got)
	}
	if got := highest([]string{"21.1.9-beta", "21.1.10-beta"}); got != "21.1.10-beta" {
		t.Errorf("got %q", got)
	}
}

// TestCommand builds the arguments for a version with a mod loader that brings
// a newer library.
func TestCommand(t *testing.T) {
	var game, loader version
	for text, v := range map[string]*version{
		`{"id":"1.21","type":"release","mainClass":"net.minecraft.Main","assetIndex":{"id":"17"},
			"libraries":[{"name":"org.ow2.asm:asm:9.3","downloads":{"artifact":{"path":"org/ow2/asm/asm/9.3/asm-9.3.jar"}}}],
			"arguments":{"jvm":["-Djava.library.path=${natives_directory}","-cp","${classpath}"],
				"game":["--username","${auth_player_name}","--accessToken","${auth_access_token}",
					{"rules":[{"action":"allow","features":{"is_demo_user":true}}],"value":"--demo"}]}}`: &game,
		`{"mainClass":"loader.Main","libraries":[{"name":"org.ow2.asm:asm:9.6","url":"https://maven.fabricmc.net/"}],
			"arguments":{"jvm":["-DFabric=1"],"game":[]}}`: &loader,
	} {
		if err := json.Unmarshal([]byte(text), v); err != nil {
			t.Fatal(err)
		}
	}
	v := game.with(loader)
	if len(v.Libraries) != 1 || v.Libraries[0].Name != "org.ow2.asm:asm:9.6" {
		t.Fatalf("libraries: %+v", v.Libraries)
	}
	g := &Game{dir: "/data", instance: core.Instance{ID: "beans", GameVersion: "1.21", MemoryMB: 2048}, version: v,
		classpath: []string{"asm.jar"}, client: "client.jar"}
	args, words := g.command(Player{Name: "Beans", Token: "secret"}, "natives")
	line, rest := strings.Join(args, " "), strings.Join(words, " ")
	for _, want := range []string{"-Xmx2048M", "-Djava.library.path=natives", "asm.jar" + string(os.PathListSeparator) + "client.jar", "-DFabric=1"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q is missing in %s", want, line)
		}
	}
	if rest != "loader.Main --username Beans --accessToken secret" {
		t.Errorf("the game gets %s", rest)
	}
	if strings.Contains(line, "secret") {
		t.Error("everybody on the computer can see the key")
	}
	if strings.Contains(rest, "--demo") {
		t.Error("an owner got the demo")
	}
	if _, words := g.command(Player{Demo: true}, "natives"); !slices.Contains(words, "--demo") {
		t.Error("the demo is the whole game")
	}
	g.version = version{MainClass: "Main", OldArguments: "--username ${auth_player_name}"}
	_, old := g.command(Player{Demo: true}, "natives")
	if line := strings.Join(old, " "); line != "Main --demo --username Player" {
		t.Errorf("an old version gets %s", line)
	}

	// The window and the options for Java.
	g.instance.Width, g.instance.Height, g.instance.FullScreen = 1280, 720, true
	g.instance.JavaOptions = `-XX:+UseZGC "-Dhome=C:\my games"`
	args, old = g.command(Player{}, "natives")
	if line := strings.Join(old, " "); line != "Main --username Player" {
		t.Errorf("a version without arguments for its window gets %s", line)
	}
	if n := len(args); args[n-2] != "-XX:+UseZGC" || args[n-1] != `-Dhome=C:\my games` {
		t.Errorf("Java gets %q", args)
	}
	g.version.Type = "release"
	if _, old = g.command(Player{}, "natives"); strings.Join(old, " ") != "Main --username Player --width 1280 --height 720 --fullscreen" {
		t.Errorf("an old version gets %s", old)
	}
}

// TestWith puts loaders on top of games that have another ASM and LWJGL.
func TestWith(t *testing.T) {
	var game, fabric, whole version
	natives := `"natives":{"linux":"n","windows":"n","osx":"n"},"downloads":{"classifiers":{"n":{"url":"https://example.org/n"}}}`
	for text, v := range map[string]*version{
		`{"mainClass":"a","javaVersion":{"majorVersion":8},"libraries":[{"name":"org.ow2.asm:asm-all:4.1"},{"name":"x:jopt:1"},{"name":"x:lwjgl:1"},{"name":"x:lwjgl:1",` + natives + `},{"name":"x:jinput:1",` + natives + `}]}`: &game,
		`{"mainClass":"b","libraries":[{"name":"org.ow2.asm:asm:9.1"},{"name":"x:lwjgl:2",` + natives + `}]}`:                                                                                                                     &fabric,
		`{"mainClass":"c","whole":true,"javaVersion":{"majorVersion":25},"libraries":[{"name":"x:sdl:3"}]}`:                                                                                                                       &whole,
	} {
		if err := json.Unmarshal([]byte(text), v); err != nil {
			t.Fatal(err)
		}
	}
	names := func(v version) (list []string) {
		for _, l := range v.Libraries {
			files, err := l.files("/data")
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				list = append(list, filepath.Base(f.path))
			}
		}
		return list
	}
	if got := strings.Join(names(game.with(fabric)), " "); got != "asm-9.1.jar lwjgl-2-n.jar jopt-1.jar jinput-1-n.jar" {
		t.Errorf("Fabric's kind runs on %s", got)
	}
	v := game.with(whole)
	if got := strings.Join(names(v), " "); got != "sdl-3.jar" || v.Java.Major != 25 {
		t.Errorf("Cleanroom runs on %s and Java %d", got, v.Java.Major)
	}
}

// TestOnly refuses loaders that are for one version of the game.
func TestOnly(t *testing.T) {
	for l, game := range map[core.Loader]string{core.Babric: "b1.7.3", core.Cleanroom: "1.12.2"} {
		if err := Supports(l, game); err != nil {
			t.Error(err)
		}
		if err := Supports(l, "1.21.1"); err == nil || !strings.Contains(err.Error(), game) {
			t.Errorf("%s: %v", l, err)
		}
	}
}

func TestLog(t *testing.T) {
	r := ring{secret: "a-long-secret"}
	r.read(strings.NewReader(`Starting with a-long-secret
<log4j:Event logger="net.minecraft.Main" timestamp="1" level="INFO" thread="main">
  <log4j:Message><![CDATA[Hello
	second line]]></log4j:Message>
</log4j:Event>
<log4j:Event logger="x" timestamp="1" level="ERROR" thread="Render thread">
  <log4j:Message><![CDATA[Oh no]]></log4j:Message>
  <log4j:Throwable><![CDATA[java.lang.Error: broken
	at x.y(Z.java:1)
]]></log4j:Throwable>
</log4j:Event>
the end without a new line`))
	lines, count := r.get()
	for i, want := range []string{"Starting with (hidden)", "/INFO]: Hello", "    second line", "[Render thread/ERROR]: Oh no",
		"java.lang.Error: broken", "    at x.y(Z.java:1)", "the end without a new line"} {
		if i >= len(lines) || !strings.HasSuffix(lines[i], want) {
			t.Fatalf("line %d should be %q in\n%s", i, want, strings.Join(lines, "\n"))
		}
	}
	if count != 7 {
		t.Errorf("%d lines in\n%s", count, strings.Join(lines, "\n"))
	}
	for range 5 * maxLines {
		r.add("more")
	}
	if lines, _ := r.get(); len(lines) != maxLines || cap(r.lines) > 5*maxLines {
		t.Errorf("keeps %d lines with room for %d", len(lines), cap(r.lines))
	}
}

// TestUnzip checks that a jar cannot write outside its folder.
func TestUnzip(t *testing.T) {
	dir := t.TempDir()
	jar := filepath.Join(dir, "bad.jar")
	f, err := os.Create(jar)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, err := z.Create("../escaped")
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("x"))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := unpack(jar, filepath.Join(dir, "natives")); err == nil {
		t.Error("no error")
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped")); err == nil {
		t.Error("a file was written outside the folder")
	}
}

func TestRift(t *testing.T) {
	d := core.Dir(t.TempDir())
	base := version{MainClass: "net.minecraft.client.main.Main", OldArguments: "--username ${auth_player_name}"}
	for game, want := range map[string]string{"1.13": "1.0.4-105", "1.13.2": "d4cd7b00ba"} {
		in := core.Instance{ID: "x", GameVersion: game, Loader: core.Rift}
		loader, number, err := installLoader(t.Context(), d, in, setup{}, &Progress{})
		if err != nil || number != want {
			t.Fatal(game, number, err)
		}
		if len(loader.Libraries) != 6 {
			t.Errorf("%d libraries", len(loader.Libraries))
		}
		for _, lib := range loader.Libraries {
			files, err := lib.files(d)
			if err != nil || len(files) != 1 || len(files[0].sha1) != 40 || !strings.HasPrefix(files[0].url, "https://") {
				t.Errorf("%s: %+v, %v", game, files, err)
			}
		}
		g := &Game{dir: d, instance: in, version: base.with(loader)}
		_, words := g.command(Player{Demo: true}, "natives")
		if line := strings.Join(words, " "); line != "net.minecraft.launchwrapper.Launch --demo --username Player --tweakClass org.dimdev.riftloader.launch.RiftLoaderClientTweaker" {
			t.Errorf("%s starts with %s", game, line)
		}
	}
	if _, _, err := rift("1.13.1"); err == nil || !strings.Contains(err.Error(), "1.13 and 1.13.2") {
		t.Errorf("a version without Rift: %v", err)
	}
	for game, want := range map[string]string{"1.13": "1.13", "1.13.1": "1.13.2", "1.21.1": "1.13.2", "": "1.13.2"} {
		if got := GameFor(core.Rift, game); got != want {
			t.Errorf("%q becomes %q", game, got)
		}
	}
	if GameFor(core.Fabric, "1.21.1") != "1.21.1" {
		t.Error("another version for Fabric")
	}
}

func TestLiteLoader(t *testing.T) {
	d := core.Dir(t.TempDir())
	base := version{MainClass: "net.minecraft.client.main.Main", OldArguments: "--username ${auth_player_name}"}
	for game, l := range liteLoaders {
		loader, number, err := liteLoader(game)
		if err != nil || number != game+"-SNAPSHOT" {
			t.Fatal(game, number, err)
		}
		for _, lib := range loader.Libraries {
			files, err := lib.files(d)
			if err != nil || len(files) != 1 || len(files[0].sha1) != 40 || !strings.HasPrefix(files[0].url, "https://") {
				t.Errorf("%s: %+v, %v", game, files, err)
			}
		}
		if len(l.sha1) != 40 || asmHashes[l.asm] == "" {
			t.Errorf("%s has no hash", game)
		}
		g := &Game{dir: d, instance: core.Instance{ID: "x", GameVersion: game, Loader: core.LiteLoader}, version: base.with(loader)}
		_, words := g.command(Player{Demo: true}, "natives")
		if line := strings.Join(words, " "); line != "net.minecraft.launchwrapper.Launch --demo --username Player --tweakClass com.mumfrey.liteloader.launch.LiteLoaderTweaker" {
			t.Errorf("%s starts with %s", game, line)
		}
	}
	_, _, err := liteLoader("1.21.1")
	if err == nil || !strings.Contains(err.Error(), "1.10, 1.11, 1.11.2, 1.12, 1.12.1 and 1.12.2") {
		t.Errorf("a version without LiteLoader: %v", err)
	}
	if Supports(core.Fabric, "1.21.1") != nil {
		t.Error("Fabric is not supported")
	}
}

// TestOrnithe asks the real service.
func TestOrnithe(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	d := core.Dir(t.TempDir())
	for _, game := range []string{"1.12", "1.12.1", "1.12.2"} {
		loader, number, err := installLoader(t.Context(), d, core.Instance{GameVersion: game, Loader: core.Ornithe}, setup{}, &Progress{})
		if err != nil || number == "" {
			t.Fatal(game, number, err)
		}
		var names []string
		for _, l := range loader.Libraries {
			names = append(names, l.key())
			if files, err := l.files(d); err != nil || len(files) != 1 || !strings.HasPrefix(files[0].url, "https://") {
				t.Errorf("%s: %+v, %v", game, files, err)
			}
		}
		for _, want := range []string{"net.fabricmc:fabric-loader", "net.ornithemc:calamus-intermediary-gen2", "org.slf4j:slf4j-api", "org.apache.logging.log4j:log4j-core", "net.ornithemc:flap"} {
			if !slices.Contains(names, want) {
				t.Errorf("%s lacks %s", game, want)
			}
		}
	}
	if _, v, err := LoaderVersions(t.Context(), core.Ornithe, "1.21.1"); err == nil {
		t.Errorf("there is %s for a version without Ornithe", v)
	}
}

// TestOffered asks the real services for the versions of every loader.
func TestOffered(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	for l, game := range map[core.Loader]string{
		core.Fabric: "1.21.1", core.Quilt: "1.21.1", core.LegacyFabric: "1.8.9", core.Ornithe: "1.12.2", core.NeoForge: "1.21.1", core.Forge: "1.20.1",
		core.Babric: "b1.7.3", core.Cleanroom: "1.12.2",
	} {
		list, best, err := LoaderVersions(t.Context(), l, game)
		if err != nil || len(list) < 5 || !slices.Contains(list, best) || compare(list[0], list[len(list)-1]) <= 0 {
			t.Errorf("%s: %d versions, best %q, %v", l, len(list), best, err)
			continue
		}
		t.Logf("%s: %d versions from %s to %s, best %s", l, len(list), list[0], list[len(list)-1], best)
	}
	for l, games := range map[core.Loader][2][]string{ // with and without
		core.Vanilla:      {{"1.21.1", "b1.7.3"}, nil},
		core.Fabric:       {{"1.21.1", "1.14", "24w33a"}, {"1.13.2", "1.8.9"}},
		core.Quilt:        {{"1.21.1", "1.14.4"}, {"1.14.3", "1.12.2"}},
		core.LegacyFabric: {{"1.12.2", "1.8.9"}, {"1.12.1", "1.21.1"}},
		core.Ornithe:      {{"1.12.2", "b1.7.3"}, {"1.21.1", "1.15"}},
		core.NeoForge:     {{"26.4", "1.21", "1.21.1", "1.20.1"}, {"1.20", "1.19.2", "1.12.2", "b1.7.3"}},
		core.Forge:        {{"1.21.1", "1.12.2", "1.7.10", "1.5.2"}, {"1.17", "1.20.5", "1.5.1", "1.2.5", "b1.7.3"}},
		core.Babric:       {{"b1.7.3"}, {"1.21.1"}},
		core.Cleanroom:    {{"1.12.2"}, {"1.12.1"}},
	} {
		has, err := Games(t.Context(), l)
		if err != nil {
			t.Errorf("%s: %v", l, err)
			continue
		}
		for i, list := range games {
			for _, game := range list {
				if has(game) != (i == 0) {
					t.Errorf("%s for %s: %v", l, game, i != 0)
				}
			}
		}
	}
	if _, v, err := LoaderVersions(t.Context(), core.LegacyFabric, "1.21.1"); err == nil {
		t.Errorf("there is %s for a version without Legacy Fabric", v)
	}
}
