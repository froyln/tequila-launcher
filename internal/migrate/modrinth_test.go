package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// modrinthApp makes a folder of the app from one of the test databases.
func modrinthApp(t *testing.T, name string) string {
	t.Helper()
	app := filepath.Join(t.TempDir(), "ModrinthApp")
	for _, end := range []string{"", "-wal"} {
		if data, err := os.ReadFile(filepath.Join("testdata", name+end)); err == nil {
			write(t, app, map[string]string{"app.db" + end: string(data)})
		}
	}
	return app
}

func TestModrinth(t *testing.T) {
	app := modrinthApp(t, "modrinth.db")
	write(t, app, map[string]string{"profiles/Farm (1)/mods/sodium.jar": "s", "profiles/Farm (1)/saves/World/level.dat": "w",
		"profiles/plain/options.txt": "o", "profiles/odd/options.txt": "o", "profiles/unknown/options.txt": "o"})
	write(t, filepath.Dir(app), map[string]string{"outside/options.txt": "o"})
	before := tree(t, app)
	list := Find([]string{app, app})
	if len(list) != 3 {
		t.Fatalf("found %+v", list)
	}
	farm, odd, plain := list[0], list[1], list[2]
	if farm.Launcher != "Modrinth App" || farm.In.Name != "Farm: the best" || farm.In.Group != "Friends" || farm.In.GameVersion != "1.21.1" ||
		farm.In.Loader != core.Fabric || farm.In.LoaderVersion != "0.18.5" || farm.In.Played.Year() != 2026 || len(farm.Lacks) > 0 {
		t.Errorf("farm: %+v", farm)
	}
	if odd.In.Loader != core.Babric || odd.In.LoaderVersion != "3" || len(odd.Lacks) > 0 {
		t.Errorf("odd: %+v", odd)
	}
	if plain.In.Loader != core.Vanilla || !plain.In.Played.IsZero() || len(plain.Lacks) > 0 {
		t.Errorf("plain: %+v", plain)
	}
	if n := len(Find([]string{filepath.Join(app, "profiles")})); n != 3 {
		t.Errorf("%d in the folder with instances", n)
	}
	if l := Find([]string{filepath.Join(app, "profiles", "plain")}); len(l) != 1 || l[0].In.Name != "Plain" {
		t.Errorf("one instance: %+v", l)
	}

	d := core.Dir(t.TempDir())
	in, err := Copy(t.Context(), d, farm, site{}, 2048, &mods.Job{})
	if err != nil {
		t.Fatal(err)
	}
	if items, err := mods.List(d, in.ID); err != nil || len(items) != 1 || items[0].Title != "Sodium" {
		t.Errorf("items %+v, %v", items, err)
	}
	if _, err := os.Stat(filepath.Join(d.GameDir(in.ID), "saves", "World", "level.dat")); err != nil {
		t.Error(err)
	}
	if tree(t, app) != before {
		t.Error("the original was changed")
	}
}

func TestModrinth2025(t *testing.T) {
	app := modrinthApp(t, "modrinth-2025.db")
	write(t, app, map[string]string{"profiles/castle/options.txt": "o"})
	list := Find([]string{app})
	if len(list) != 1 || list[0].In.Name != "Castle" || list[0].In.Group != "Old ones" || list[0].In.Loader != core.NeoForge ||
		list[0].In.LoaderVersion != "47.1.106" || list[0].In.PlayedSeconds != 3600 || list[0].In.MemoryMB != min(3000, core.MemoryLimit()) {
		t.Errorf("%+v", list)
	}
	data, err := os.ReadFile(filepath.Join(app, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, app, map[string]string{"app.db": strings.ReplaceAll(string(data), "neoforge", "newforge")})
	if list := Find([]string{app}); len(list) != 1 || list[0].In.Loader != core.Vanilla || list[0].In.LoaderVersion != "" || len(list[0].Lacks) != 1 || list[0].Lacks[0] != "newforge" {
		t.Errorf("with an unknown loader: %+v", list)
	}
	write(t, app, map[string]string{"app.db": "not a database"})
	if list := Find([]string{app}); len(list) != 0 {
		t.Errorf("from a broken one: %+v", list)
	}
}
