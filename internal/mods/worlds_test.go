package mods

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
)

func makeWorld(t *testing.T, d core.Dir, id, folder, level string, day int) {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.Write([]byte(level))
	z.Close()
	file := filepath.Join(d.GameDir(id), "saves", folder, "level.dat")
	at := time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC)
	if err := core.WriteFile(file, b.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestDataPacks(t *testing.T) {
	d, in, s := setup(t)
	in.Loader = core.Vanilla
	makeWorld(t, d, in.ID, "one", "\x0a\x00\x00\x08\x00\x09LevelName\x00\x05Farm\x21\x03", 1)
	makeWorld(t, d, in.ID, "two", "\x08\x00\x09LevelName\x00\x99cut", 2)
	if err := os.MkdirAll(filepath.Join(d.GameDir(in.ID), "saves", "no world"), 0o755); err != nil {
		t.Fatal(err)
	}
	worlds, err := Worlds(d, in.ID)
	if err != nil || len(worlds) != 2 || worlds[0].Name != "two" || worlds[1].Name != "Farm!" {
		t.Fatalf("worlds %+v, %v", worlds, err)
	}

	// The project "both" is a mod and a data pack, as many are.
	pack := func(id string, day int, needs ...string) content.Version {
		v := s.all["sodium"][1]
		v.ID, v.Name, v.Loaders, v.Dependencies = id, id, []string{"datapack"}, nil
		v.Published = time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC)
		v.File.URL = v.File.URL[:len(v.File.URL)-len("sodium-2")] + id
		v.File.Name, v.File.SHA1, v.File.Size = id+".zip", hashOf("/"+id), int64(len(id)+1)
		for _, n := range needs {
			v.Dependencies = append(v.Dependencies, content.Dependency{ProjectID: n, Required: true})
		}
		return v
	}
	mod := s.all["sodium"][2]
	s.all["both"] = []content.Version{pack("both-2", 5), pack("both-1", 1), mod}
	s.all["addon"] = []content.Version{pack("addon-1", 1, "both")}
	s.all["formod"] = []content.Version{pack("formod-1", 1, "sodium")}
	ask := func(id, world string, v *content.Version) []Want {
		return []Want{{Kind: content.DataPack, World: world, Project: content.Project{ID: id, Title: id}, Version: v}}
	}
	install := func(w []Want) {
		t.Helper()
		if _, err := Install(t.Context(), d, s, in, w, &Job{}); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(what string, want ...string) {
		t.Helper()
		var got []string
		list, err := List(d, in.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range list {
			got = append(got, filepath.ToSlash(i.path(d, in.ID)[len(d.GameDir(in.ID))+1:]))
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: %q", what, got)
		}
	}
	for _, w := range []string{"", "three", "no world", "..", "../saves/one"} {
		if _, err := Install(t.Context(), d, s, in, ask("both", w, nil), &Job{}); err == nil {
			t.Errorf("installed into world %q", w)
		}
	}
	if _, err := Install(t.Context(), d, s, in, ask("formod", "one", nil), &Job{}); err == nil {
		t.Error("a mod it needs was installed without a loader")
	}

	install(ask("both", "one", &s.all["both"][1]))
	install(ask("addon", "two", nil))
	expect("each world has its own", "saves/one/datapacks/both-1.zip", "saves/two/datapacks/addon-1.zip", "saves/two/datapacks/both-2.zip")

	list, _ := List(d, in.ID)
	at := slices.IndexFunc(list, func(i Item) bool { return i.World == "one" })
	if list[at].WorldName != "Farm!" || len(list[at].NeededBy(list)) != 0 {
		t.Errorf("item %+v, needed by %v", list[at], list[at].NeededBy(list))
	}
	if err := Turn(d, in.ID, list[at], false); err != nil {
		t.Fatal(err)
	}
	list, _ = List(d, in.ID)
	found, err := Updates(t.Context(), d, []content.Source{s}, in, list)
	if err != nil || len(found["Test"]) != 1 || !found["Test"][0].For(list[at]) {
		t.Fatalf("updates %+v, %v", found, err)
	}
	install(found["Test"])
	expect("updated in one world, still off", "saves/one/datapacks/both-2.zip.disabled", "saves/two/datapacks/addon-1.zip", "saves/two/datapacks/both-2.zip")

	// With a loader, the mod can be next to them, and is not replaced by them.
	in.Loader = core.Fabric
	w := want("both")
	install(w)
	install(ask("formod", "one", nil))
	expect("mods as well", "mods/sodium-1.jar", "mods/sodium-2.jar", "saves/one/datapacks/both-2.zip.disabled", "saves/one/datapacks/formod-1.zip", "saves/two/datapacks/addon-1.zip", "saves/two/datapacks/both-2.zip")
	list, _ = List(d, in.ID)
	for _, i := range list {
		if i.World == "two" && i.Project == "both" {
			if err := Remove(d, in.ID, i); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.RemoveAll(filepath.Join(d.GameDir(in.ID), "saves", "one")); err != nil {
		t.Fatal(err)
	}
	expect("the world is gone", "mods/sodium-1.jar", "mods/sodium-2.jar", "saves/two/datapacks/addon-1.zip")
}
