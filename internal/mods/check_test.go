package mods

import (
	"archive/zip"
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

func TestRanges(t *testing.T) {
	for _, c := range []struct {
		want, version string
		fits          answer
	}{
		{"*", "1.0", yes}, {">=1.2", "1.2", yes}, {">=1.2", "1.1.9", no}, {">1.2", "1.2", no}, {"<=1.2.0", "1.2", yes},
		{"1.21.x", "1.21.4", yes}, {"1.21.x", "1.22", no}, {"1.x", "2.0", no}, {"~1.21", "1.21.8", yes}, {"~1.21.4", "1.21.1", no}, {"~1.21", "1.22", no},
		{"^1.2", "1.9", yes}, {"^1.2", "2.0", no}, {"=1.0+a", "1.0+b", yes}, {"1.0", "1.0.0", yes},
		{">=1.21 <1.21.2-", "1.21.1", yes}, {">=1.21 <1.21.2-", "1.21.2", no}, {"<1.21.2-", "1.21.2-beta.1", no},
		{">=1.0-beta.2", "1.0-beta.10", yes}, {">=1.0", "1.0-rc.1", no}, {">=0.6", "0.6.13+mc1.21.1", yes},
		{">=1.0", "${version}", unknown}, {">=mine", "1.0", unknown}, {">= 1.0", "2.0", unknown}, {"<1 >=mine", "2", no},
	} {
		if got := inFabric(c.want, c.version); got != c.fits {
			t.Errorf("fabric %q %q: %v", c.want, c.version, got)
		}
	}
	for _, c := range []struct {
		want, version string
		fits          answer
	}{
		{"[1.20.1,1.21)", "1.20.4", yes}, {"[1.20.1,1.21)", "1.21", no}, {"[1.20.1, 1.21)", "1.20", no}, {"(,1.0]", "1.0", yes}, {"[1.0]", "1.1", no}, {"[47,)", "47.2.0", yes},
		{"[1,2),[3,4)", "3.5", yes}, {"[1,2),[3,4)", "2.5", no}, {"1.0", "0.1", yes}, {"[21.1.0,)", "21.0.1-beta", no}, {"[1.0-beta,)", "1.0", unknown}, {"[2.0,)", "", unknown},
		{"[1.20.1-5.0,)", "1.20.1-4.0", unknown}, {"[1.0", "1", unknown},
	} {
		if got := inMaven(c.want, c.version); got != c.fits {
			t.Errorf("maven %q %q: %v", c.want, c.version, got)
		}
	}
}

func jar(t *testing.T, files ...string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		w, err := z.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(files[i+1]))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestCheck(t *testing.T) {
	fabric := func(text string, more ...string) string {
		return jar(t, append([]string{"fabric.mod.json", `{"schemaVersion":1,` + text + `}`}, more...)...)
	}
	forge := func(name, text string) string {
		return jar(t, name, text, "META-INF/MANIFEST.MF", "Manifest-Version: 1.0\r\nImplementation-Version: 3.1\r\n")
	}
	const neo, old = "META-INF/neoforge.mods.toml", "META-INF/mods.toml"
	api := fabric(`"id":"fabric-api","name":"Fabric API","version":"0.100","provides":["fabric"],"jars":[{"file":"META-INF/jars/a.jar"}]`,
		"META-INF/jars/a.jar", fabric(`"id":"fabric-screen-api-v1","version":"2.0"`))
	on1211 := core.Instance{GameVersion: "1.21.1", Loader: core.Fabric, LoaderVersion: "0.16.0"}
	with := func(loader core.Loader, game, version string) core.Instance {
		return core.Instance{GameVersion: game, Loader: loader, LoaderVersion: version}
	}
	for name, c := range map[string]struct {
		in    core.Instance
		files map[string]string
		want  []string
	}{
		"fine": {on1211, map[string]string{"api.jar": api,
			"a.jar":      fabric("\"id\":\"a\",\"description\":\"two\nlines\",\"depends\":{\"fabric\":\"*\",\"fabric-screen-api-v1\":\">=1\",\"minecraft\":[\"1.20.x\",\"1.21.x\"],\"java\":\">=99\",\"fabricloader\":\">=0.15\"},\"breaks\":{\"b\":\"<2\",\"gone\":\"*\"}"),
			"b.jar":      fabric(`"id":"b","version":"2.1","recommends":{"other":"*"}`),
			"server.jar": fabric(`"id":"s","environment":"server","depends":{"nothing":"*"}`),
			"lib.jar":    jar(t, "a.class", ""), "broken.jar": "no zip", "odd.jar": jar(t, "fabric.mod.json", "{"), "old.jar.disabled": fabric(`"id":"b"`)}, nil},
		"missing": {on1211, map[string]string{
			"a.jar":          fabric(`"id":"a","name":"Apple","depends":{"fabric-api":"*","b":"*","c":"*"}`),
			"b.jar.disabled": fabric(`"id":"b","name":"Bean"`),
		}, []string{"Apple needs Bean, which is turned off.", "Apple needs Fabric API, which is not installed.", "Apple needs c, which is not installed."}},
		"versions": {on1211, map[string]string{
			"a.jar": fabric(`"id":"a","name":"Apple","depends":{"b":">=2","fabricloader":">=0.17"},"breaks":{"c":"<=1"}`),
			"b.jar": fabric(`"id":"b","name":"Bean","version":"1.5"`),
			"c.jar": fabric(`"id":"c","name":"Corn","version":"1.0"`),
			"d.jar": fabric(`"id":"d","name":"Dill","depends":{"minecraft":"~1.20","nothing":"*"}`),
		}, []string{"Apple does not work with Corn 1.0.", "Apple needs Bean 2 or newer, and 1.5 is installed.",
			"Apple needs Fabric 0.17 or newer, and this instance has 0.16.0.", "Dill is not made for Minecraft 1.21.1."}},
		"overlooked": {on1211, map[string]string{"../config/fabric_loader_dependencies.json": "{}", "a.jar": fabric(`"id":"a","depends":{"b":"*"}`)}, nil},
		"twice": {on1211, map[string]string{"a-1.jar": fabric(`"id":"a","name":"Apple"`), "a-2.jar": fabric(`"id":"a","name":"Apple"`)},
			[]string{"Apple is there more than once: a-1.jar and a-2.jar. Keep only one of them."}},
		"replaced": {on1211, map[string]string{"indium.jar": fabric(`"id":"indium","depends":{"sodium":"0.5"}`), "sodium.jar": fabric(`"id":"sodium","version":"0.6","provides":["indium"]`)}, nil},
		"snapshot": {with(core.Fabric, "26w01a", "0.16.0"), map[string]string{"a.jar": fabric(`"id":"a","depends":{"minecraft":"~1.20"}`)}, nil},
		"wrong loader": {on1211, map[string]string{"a.jar": forge(neo, "[[mods]]\nmodId='a'"), "both.jar": jar(t, neo, "", "fabric.mod.json", `{"id":"b"}`)},
			[]string{"a.jar is for NeoForge, and this instance has Fabric."}},
		"quilt": {with(core.Quilt, "1.21.1", "0.27"), map[string]string{
			"q.jar": jar(t, "quilt.mod.json", `{"quilt_loader":{"id":"q","version":"1","metadata":{"name":"Quill"},"depends":["quilt_loader",{"id":"a:b","versions":">=1"},{"id":"c","optional":true},[{"id":"x"}],{"id":"minecraft","versions":">=1.21"}]}}`),
			"f.jar": fabric(`"id":"f","depends":{"fabricloader":">=99"}`),
		}, []string{"Quill needs b, which is not installed."}},
		"neoforge": {with(core.NeoForge, "1.21.1", "21.1.95"), map[string]string{
			"a.jar": forge(neo, `# a comment
modLoader="javafml"
[[mods]] # the mod
modId="a"
version="${file.jarVersion}"
displayName="Apple"
description='''
[[mods]]
modId="no"
'''
authors=["x]", 'y']
[[dependencies.a]]
modId="neoforge"
type="required"
versionRange="[21.2,)"
[[dependencies."a"]]
modId="b"
type="required"
versionRange="[2,3)"
[[dependencies.a]]
modId="c"
type="optional"
[[dependencies.a]]
modId="d"
type="incompatible"
[[dependencies.a]]
modId="e"
side="SERVER"
`),
			"b.jar":   forge(neo, "[[mods]]\nmodId=\"b\"\nversion=\"${file.jarVersion}\"\ndisplayName=\"Bean\""),
			"d.jar":   forge(neo, "[[mods]]\r\nmodId=\"d\"\r\nversion=\"1\"\r\ndisplayName=\"Dill\"\r\n"),
			"old.jar": forge(old, "[[mods]]\nmodId=\"o\""),
		}, []string{"Apple does not work with Dill 1.", "Apple needs Bean [2,3), and 3.1 is installed.",
			"Apple needs NeoForge 21.2 or newer, and this instance has 21.1.95.", "old.jar is for Forge, and this instance has NeoForge."}},
		"forge": {with(core.Forge, "1.20.1", "47.2.0"), map[string]string{
			"a.jar": jar(t, old, "[[mods]]\nmodId=\"a\"\n[[dependencies.a]]\nmodId=\"forge\"\nmandatory=true\nversionRange=\"[47,)\"\n[[dependencies.a]]\nmodId=\"lib\"\nmandatory=true\n[[dependencies.a]]\nmodId=\"free\"\nmandatory=false\n",
				"META-INF/jarjar/lib.jar", jar(t, old, "[[mods]]\nmodId=\"lib\"")),
			"b.jar": jar(t, old, "[[mods]]\nmodId=\"b\"\ndisplayName=\"Bean\"\n[[dependencies.b]]\nmodId=\"minecraft\"\nmandatory=true\nversionRange=\"[1.19,1.20)\""),
		}, []string{"Bean is not made for Minecraft 1.20.1."}},
		"full forge": {with(core.Forge, "1.20.1", "1.20.1-47.2.0"), map[string]string{
			"a.jar": forge(old, "[[mods]]\nmodId=\"a\"\n[[dependencies.a]]\nmodId=\"forge\"\nmandatory=true\nversionRange=\"[47,)\""),
			"b.jar": forge(old, "[[mods]]\nmodId=\"b\"\ndisplayName=\"Bean\"\n[[dependencies.b]]\nmodId=\"forge\"\nmandatory=true\nversionRange=\"[47.3,)\""),
		}, []string{"Bean needs Forge 47.3 or newer, and this instance has 47.2.0."}},
		"first neoforge": {with(core.NeoForge, "1.20.1", "1.20.1-47.1.106"), map[string]string{
			"a.jar": forge(old, "[[mods]]\nmodId=\"a\"\n[[dependencies.a]]\nmodId=\"forge\"\nmandatory=true\nversionRange=\"[47,)\""),
		}, nil},
		"connector": {with(core.Forge, "1.20.1", "47.2.0"), map[string]string{"c.jar": forge(old, "[[mods]]\nmodId=\"connectormod\""), "f.jar": fabric(`"id":"f"`)}, nil},
		"old forge": {with(core.Forge, "1.12.2", "14.23.5.2859"), map[string]string{
			"a.jar": jar(t, "mcmod.info", `[{"modid":"a","name":"Apple"}]`), "b.jar": jar(t, "mcmod.info", `{"modList":[{"modid":"a","name":"Apple"}]}`),
			"c.jar": jar(t, "mcmod.info", `[{"modid":"examplemod"}]`), "d.jar": jar(t, "mcmod.info", `[{"modid":"examplemod"}]`),
		}, []string{"Apple is there more than once: a.jar and b.jar. Keep only one of them."}},
		"cleanroom": {with(core.Cleanroom, "1.12.2", "0.7.21-alpha"), map[string]string{"a.jar": jar(t, "mcmod.info", `[{"modid":"a"}]`), "fugue.jar": jar(t, "mcmod.info", `[{"modid":"fugue"}]`), "f.jar": fabric(`"id":"f"`)},
			[]string{"Cleanroom asks for Scalar, as some older mods crash without it.", "f.jar is for Fabric, and this instance has Cleanroom."}},
		"babric": {with(core.Babric, "b1.7.3", "0.20.1"), map[string]string{"a.jar": fabric(`"id":"a","name":"Apple","depends":{"minecraft":"1.0.0-beta.7.3","b":"*"}`)},
			[]string{"Apple needs b, which is not installed."}},
		"rift": {with(core.Rift, "1.13.2", "x"), map[string]string{
			"a.jar": jar(t, "riftmod.json", `{"id":"a","name":"Apple","authors":["x"],"listeners":["a.B"]}`), "b.jar": jar(t, "riftmod.json", `{"id":"a","name":"Apple"}`),
			"c.jar": jar(t, "riftmod.json", `{"id":"c"}`, "mcmod.info", "[]"), "f.jar": fabric(`"id":"f"`),
		}, []string{"Apple is there more than once: a.jar and b.jar. Keep only one of them.", "f.jar is for Fabric, and this instance has Rift."}},
		"liteloader": {with(core.LiteLoader, "1.12.2", "x"), map[string]string{"a.jar": fabric(`"id":"a","depends":{"b":"*"}`)}, nil},
	} {
		d := core.Dir(t.TempDir())
		c.in.ID = "beans"
		for file, data := range c.files {
			if err := core.WriteFile(filepath.Join(d.GameDir("beans"), "mods", filepath.FromSlash(file)), []byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		list, err := Check(t.Context(), d, c.in)
		if err != nil {
			t.Fatal(name, err)
		}
		var got []string
		for _, p := range list {
			if (p.Item.Kind != content.Mod || p.Item.File == "") && p.Page == "" {
				t.Errorf("%s: about %+v", name, p.Item)
			}
			got = append(got, p.Text)
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %s\nwant %s", name, strings.Join(got, "\n     "), strings.Join(c.want, "\n     "))
		}
		if again, _ := Check(t.Context(), d, c.in); len(again) != len(list) || ProblemsKey(again) != ProblemsKey(list) {
			t.Errorf("%s: another answer the second time", name)
		}
		lang.Use("es")
		again, _ := Check(t.Context(), d, c.in)
		lang.Use("en")
		if ProblemsKey(again) != ProblemsKey(list) || len(list) > 0 && again[0].Text == list[0].Text {
			t.Errorf("%s: other problems in another language", name)
		}
	}
}

func FuzzManifest(f *testing.F) {
	f.Add("[[mods]]\nmodId=\"a\"\n[a.b]\nx=[1,{b='c'}]\ny='''z'''")
	f.Add(`{"quilt_loader":{"id":"a","depends":["b",{"id":1}]}}`)
	f.Fuzz(func(t *testing.T, s string) {
		readForge([]byte(s))
		readFabric([]byte(s))
		readQuilt([]byte(s))
		readOldForge([]byte(s))
		inFabric(s, "1.0")
		inFabric(">=1", s)
		inMaven(s, "1.0")
	})
}
