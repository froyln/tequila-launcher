package migrate

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/mods"
)

type site struct{ fail bool }

func (s site) Lookup(_ context.Context, hashes []string) (map[string]content.Found, error) {
	if s.fail {
		return nil, errors.New("offline")
	}
	return map[string]content.Found{hashes[0]: {Kind: content.Mod, Project: content.Project{ID: "S", Title: "Sodium"}, Version: content.Version{ID: "1", Name: "one"}}}, nil
}

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := core.WriteFile(filepath.Join(root, name), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
}

// tree lists all files with what is in them and when they changed.
func tree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		rel, _ := filepath.Rel(root, p)
		b.WriteString(rel)
		if info.Mode().IsRegular() {
			data, _ := os.ReadFile(p)
			b.WriteString("=" + string(data) + info.ModTime().String())
		}
		b.WriteString("\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func pack(components string) string { return `{"formatVersion":1,"components":[` + components + `]}` }

func TestMigrate(t *testing.T) {
	prism, multi := filepath.Join(t.TempDir(), "PrismLauncher"), filepath.Join(t.TempDir(), "mmc")
	write(t, prism, map[string]string{
		"prismlauncher.cfg":                            "[General]\nInstanceDir=games\nMaxMemAlloc=9999\n",
		"games/instgroups.json":                        `{"formatVersion":"1","groups":{"Friends":{"hidden":false,"instances":["one"]}}}`,
		"games/one/instance.cfg":                       "[General]\nname=\"Caf\\xe9 \\\"A, B\\\"\"\nOverrideMemory=true\nMaxMemAlloc=3000\nlastLaunchTime=1798496927135\ntotalTimePlayed=2039449\nOverrideJavaArgs=true\nJvmArgs=\"-XX:+UseZGC -Dx=\\\"a b\\\"\"\nOverrideWindow=true\nMinecraftWinWidth=1280\nMinecraftWinHeight=720\n[UI]\nname=wrong\n",
		"games/one/mmc-pack.json":                      pack(`{"uid":"org.lwjgl3","version":"3","dependencyOnly":true},{"uid":"net.minecraft","version":"1.21.1"},{"uid":"net.fabricmc.intermediary","version":"1.21.1","dependencyOnly":true},{"uid":"net.fabricmc.fabric-loader","version":"0.18.5"}`),
		"games/one/minecraft/a":                        "", // Prism uses this folder if both are there
		"games/one/.minecraft/old":                     "",
		"games/one/minecraft/mods/sodium.jar.disabled": "s",
		"games/one/minecraft/mods/zzz.jar":             "z",
		"games/one/minecraft/saves/World/level.dat":    "w",
		"games/two/instance.cfg":                       "name=Lite\nOverrideMemory=false\nMaxMemAlloc=1024\nlastLaunchTime=5\nOverrideJavaArgs=false\nJvmArgs=-Dno\nOverrideWindow=true\nMinecraftWinWidth=1\nMinecraftWinHeight=1\n",
		"games/two/mmc-pack.json":                      pack(`{"uid":"net.minecraft","version":"1.12.2"},{"uid":"com.mumfrey.liteloader","version":"x"},{"uid":"custom.jar","cachedName":"My jar"},{"uid":"net.minecraftforge","version":"1","disabled":true}`),
		"games/two/.minecraft/options.txt":             "o",
		"games/broken/instance.cfg":                    "name=Broken\n",
		"games/broken/mmc-pack.json":                   "{",
		"games/empty/instance.cfg":                     "name=No game folder\n",
		"games/empty/mmc-pack.json":                    pack(`{"uid":"net.minecraft","version":"1.12.2"}`),
		"games/.hidden/instance.cfg":                   "name=Hidden\n",
	})
	write(t, multi, map[string]string{
		"multimc.cfg":                      "InstanceDir=instances\n",
		"instances/m/instance.cfg":         "name=\n",
		"instances/m/mmc-pack.json":        pack(`{"uid":"net.minecraft","version":"1.20.1"},{"uid":"net.neoforged","version":"21"}`),
		"instances/m/.minecraft/saves/x/a": "1",
	})
	list := Find([]string{prism, multi, filepath.Join(prism, "nowhere"), prism})
	if len(list) != 3 {
		t.Fatalf("found %+v", list)
	}
	one, two, m := list[0], list[1], list[2]
	if one.In.Name != `Café "A, B"` || one.Launcher != "Prism Launcher" || one.In.Group != "Friends" || one.In.MemoryMB != min(3000, core.MemoryLimit()) ||
		one.In.Loader != core.Fabric || one.In.LoaderVersion != "0.18.5" || one.In.GameVersion != "1.21.1" || one.In.Played.Year() != 2026 || one.In.PlayedSeconds != 2039449 || two.In.PlayedSeconds != 0 || len(one.Lacks) > 0 {
		t.Errorf("one: %+v", one)
	}
	if one.In.JavaOptions != `-XX:+UseZGC -Dx="a b"` || one.In.Width != 1280 || one.In.Height != 720 || two.In.JavaOptions != "" || two.In.Width != 0 {
		t.Errorf("settings of one: %+v, and of two: %+v", one.In, two.In)
	}
	if two.In.Loader != core.LiteLoader || two.In.MemoryMB != 0 || strings.Join(two.Lacks, "+") != "My jar" {
		t.Errorf("two: %+v", two)
	}
	if m.In.Name != "m" || m.Launcher != "MultiMC" || m.In.Loader != core.NeoForge {
		t.Errorf("m: %+v", m)
	}
	for components, want := range map[string]string{
		`{"uid":"net.minecraft","version":"1.7.10"},{"uid":"com.mumfrey.liteloader","version":"1.7.10_04"}`:                                               "None lacks LiteLoader",
		`{"uid":"net.minecraft","version":"1.12.2"},{"uid":"com.mumfrey.liteloader","version":"x"},{"uid":"net.minecraftforge","version":"14.23.5.2847"}`: "Forge lacks LiteLoader",
		`{"uid":"net.minecraft","version":"1.13.2"},{"uid":"org.dimdev.rift","version":"x"}`:                                                              "Rift lacks ",
		`{"uid":"net.minecraft","version":"1.13.1"},{"uid":"org.dimdev.rift","version":"x"}`:                                                              "None lacks Rift",
	} {
		dir := t.TempDir()
		write(t, dir, map[string]string{"instance.cfg": "name=x\n", "mmc-pack.json": pack(components), "minecraft/a": ""})
		if l := Find([]string{dir}); len(l) != 1 || l[0].In.Loader.String()+" lacks "+strings.Join(l[0].Lacks, "+") != want {
			t.Errorf("%s: %+v", want, l)
		}
	}
	// The folder with the instances, and that of a single one, will do as well.
	if l := Find([]string{filepath.Join(prism, "games")}); len(l) != 2 || l[0].Launcher != "Prism Launcher" {
		t.Errorf("from the folder with instances: %+v", l)
	}
	if l := Find([]string{filepath.Join(multi, "instances", "m")}); len(l) != 1 {
		t.Errorf("from one instance: %+v", l)
	}

	game := filepath.Join(prism, "games", "one", "minecraft")
	outside := filepath.Join(t.TempDir(), "shared")
	write(t, outside, map[string]string{"pack.zip": "p"})
	links := runtime.GOOS != "windows"
	if links {
		for from, to := range map[string]string{"resourcepacks": outside, "circle": game, "saves/up": "..", "lost": "/nowhere"} {
			if err := os.Symlink(to, filepath.Join(game, from)); err != nil {
				t.Fatal(err)
			}
		}
	}
	played := time.Date(2025, 5, 5, 5, 5, 5, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(game, "saves/World/level.dat"), played, played); err != nil {
		t.Fatal(err)
	}
	before, shared := tree(t, prism), tree(t, outside)
	d := core.Dir(t.TempDir())
	var j mods.Job
	size, err := one.Size(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	j.Expect(size)
	in, err := Copy(t.Context(), d, one, site{}, 2048, &j)
	if err != nil || j.Part() != 1 {
		t.Fatal(err, j.Part())
	}
	if all, err := d.ListInstances(); err != nil || len(all) != 1 || all[0].Name != one.In.Name || !all[0].Played.Equal(one.In.Played) || all[0].PlayedSeconds != 2039449 {
		t.Errorf("instances %+v, %v", all, err)
	}
	items, err := mods.List(d, in.ID)
	if err != nil || len(items) < 2 || !slices.ContainsFunc(items, func(i mods.Item) bool { return i.File == "sodium.jar" && i.Title == "Sodium" && i.Off && !i.Pack }) ||
		!slices.ContainsFunc(items, func(i mods.Item) bool { return i.File == "zzz.jar" && i.Project == "" }) {
		t.Errorf("items %+v, %v", items, err)
	}
	level := filepath.Join(d.GameDir(in.ID), "saves", "World", "level.dat")
	if info, err := os.Stat(level); err != nil || !info.ModTime().Equal(played) {
		t.Errorf("the world: %v, %v", info, err)
	}
	if links {
		copied := filepath.Join(d.GameDir(in.ID), "resourcepacks")
		if info, err := os.Lstat(copied); err != nil || info.Mode()&fs.ModeSymlink != 0 {
			t.Errorf("a link came along: %v, %v", info, err)
		}
		for _, no := range []string{"circle", "saves/up", "lost"} {
			if _, err := os.Lstat(filepath.Join(d.GameDir(in.ID), no)); err == nil {
				t.Errorf("%s was copied", no)
			}
		}
		// Changing the copy must not reach the original.
		write(t, d.GameDir(in.ID), map[string]string{"saves/World/level.dat": "changed", "resourcepacks/pack.zip": "changed"})
	}
	if _, err := Copy(t.Context(), d, two, site{fail: true}, 2048, &mods.Job{}); err != nil {
		t.Errorf("offline: %v", err)
	}

	// What fails or is stopped leaves nothing.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Copy(ctx, d, one, site{}, 2048, &mods.Job{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	freeBytes = func(string) int64 { return reserve - 1 }
	defer func() { freeBytes = core.FreeBytes }()
	if _, err := Copy(t.Context(), d, one, site{}, 2048, &mods.Job{}); err == nil || !strings.Contains(err.Error(), "full") {
		t.Errorf("a full disk: %v", err)
	}
	if left, _ := os.ReadDir(d.Instances()); len(left) != 2 {
		t.Errorf("left %v", left)
	}
	if tree(t, prism) != before || tree(t, outside) != shared {
		t.Error("the original was changed")
	}
}

// TestRealFind lists what is on this computer.
func TestRealFind(t *testing.T) {
	if os.Getenv("TEQUILA_REAL") == "" {
		t.Skip("set TEQUILA_REAL=1 to look for the launchers of this computer")
	}
	begin := time.Now()
	list := Find(Places())
	t.Log("found in", time.Since(begin))
	for _, o := range list {
		at := time.Now()
		n, err := o.Size(t.Context())
		t.Logf("%-15s %-30.30s %-8s %-8s %-12s %5d MB lacks %v, %d MB in %v, %v", o.Launcher, o.In.Name, o.In.GameVersion, o.In.Loader, o.In.LoaderVersion, o.In.MemoryMB, o.Lacks, n>>20, time.Since(at).Round(time.Millisecond), err)
	}
	if free := core.FreeBytes(t.TempDir()); free <= 0 {
		t.Error("free space", free)
	}
}

func TestOrnithe(t *testing.T) {
	names := func(name string) string {
		return `{"uid":"x","libraries":[{"name":"` + name + `","url":"https://maven.ornithemc.net/releases"}]}`
	}
	newer := `{"uid":"org.slf4j.slf4j-api","libraries":[{"name":"org.slf4j:slf4j-api:2.0.17","url":"https://libraries.minecraft.net/"}]}`
	for i, c := range []struct{ loader, names, want string }{
		{"net.fabricmc.fabric-loader", "net.ornithemc:calamus-intermediary-gen2:1.12.2", "Ornithe 0.18 lacks Mine"},
		{"net.fabricmc.fabric-loader", "net.ornithemc:calamus-intermediary:1.12.2", "Ornithe 0.18 lacks Mine"},
		{"org.quiltmc.quilt-loader", "net.ornithemc:calamus-intermediary-gen2:1.12.2", "Ornithe  lacks Mine+Quilt mods next to Ornithe"},
		{"net.fabricmc.fabric-loader", "net.fabricmc:intermediary:1.12.2", "Fabric 0.18 lacks slf4j+Mine"},
		{"net.fabricmc.fabric-loader", "net.legacyfabric:intermediary:1.12.2", "Legacy Fabric 0.18 lacks slf4j+Mine"},
		{"net.fabricmc.fabric-loader", "babric:intermediary-upstream:b1.7.3", "Babric 0.18 lacks slf4j+Mine"},
		{"net.minecraftforge", "com.cleanroommc:cleanroom:0.7.21-alpha", "Cleanroom 0.18 lacks slf4j+Mine"},
	} {
		dir := t.TempDir()
		write(t, dir, map[string]string{"instance.cfg": "name=x\n", "minecraft/a": "", "patches/net.fabricmc.intermediary.json": names(c.names), "patches/net.minecraftforge.json": names(c.names),
			"patches/org.slf4j.slf4j-api.json": newer, "patches/mine.json": `{"libraries":[{"name":"a:b:1","url":"https://example.com/"}]}`,
			"mmc-pack.json": pack(`{"uid":"net.minecraft","version":"1.12.2"},{"uid":"net.fabricmc.intermediary","version":"1.12.2","dependencyOnly":true},{"uid":"` + c.loader +
				`","version":"0.18"},{"uid":"org.slf4j.slf4j-api","cachedName":"slf4j"},{"uid":"net.ornithemc.flap","cachedName":"Flap"},{"uid":"mine","cachedName":"Mine"}`)})
		l := Find([]string{dir})
		if len(l) != 1 {
			t.Fatal(i, l)
		}
		if got := l[0].In.Loader.String() + " " + l[0].In.LoaderVersion + " lacks " + strings.Join(l[0].Lacks, "+"); got != c.want {
			t.Errorf("%d: got %q, want %q", i, got, c.want)
		}
	}
}
