package mods

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
)

func oneFile(t *testing.T, a, b string, want bool) {
	t.Helper()
	x, err := os.Stat(a)
	y, err2 := os.Stat(b)
	if err != nil || err2 != nil || os.SameFile(x, y) != want {
		t.Errorf("%s and %s: want one file: %v, %v, %v", a, b, want, err, err2)
	}
}

func TestSharedPack(t *testing.T) {
	d, s := core.Dir(t.TempDir()), newPackSite(t)
	s.files["/a.jar"], s.files["/b.zip"] = []byte("aaa"), []byte("bbb")
	index := `{"formatVersion":1,"game":"minecraft","name":"P","files":[{"path":"mods/a.jar","hashes":{"sha1":"` + hashOf("aaa") + `"},"downloads":["` + s.url + `/a.jar"],"fileSize":3},{"path":"config/b.zip","hashes":{"sha1":"` + hashOf("bbb") + `"},"downloads":["` + s.url + `/b.zip"],"fileSize":3}],"dependencies":{"minecraft":"1.21.1"}}`
	install := func(v content.Version) string {
		t.Helper()
		j := &Job{}
		in, _, err := InstallPack(t.Context(), d, s, content.Project{ID: "P", Title: "Pack"}, v, 2048, j)
		if err != nil || j.Part() != 1 {
			t.Fatalf("%v, progress %v", err, j.Part())
		}
		return d.GameDir(in.ID)
	}
	v := s.archive("modrinth.index.json", index, "overrides/mods/own.jar", "own", "overrides/config/x.toml", "x")
	one := install(v)
	delete(s.files, "/a.jar") // it is not needed any more
	two := install(v)
	oneFile(t, filepath.Join(one, "mods", "a.jar"), filepath.Join(two, "mods", "a.jar"), true)
	oneFile(t, filepath.Join(one, "mods", "own.jar"), filepath.Join(two, "mods", "own.jar"), true)
	oneFile(t, filepath.Join(one, "config", "x.toml"), filepath.Join(two, "config", "x.toml"), false)
	oneFile(t, filepath.Join(one, "config", "b.zip"), filepath.Join(two, "config", "b.zip"), false)

	// A pack that brings another file of the same name does not write through.
	three := install(s.archive("modrinth.index.json", index, "overrides/mods/a.jar", "changed"))
	for file, want := range map[string]string{one: "aaa", two: "aaa", three: "changed"} {
		if data, err := os.ReadFile(filepath.Join(file, "mods", "a.jar")); err != nil || string(data) != want {
			t.Errorf("%s has %q, %v", file, data, err)
		}
	}
	if saved := d.Collect(); saved != 6 {
		t.Errorf("saves %d", saved)
	}
}

func TestShareExisting(t *testing.T) {
	d := core.Dir(t.TempDir())
	var games, ids []string
	for range 2 {
		in, err := d.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 2048})
		if err != nil {
			t.Fatal(err)
		}
		games, ids = append(games, d.GameDir(in.ID)), append(ids, in.ID)
		for name, text := range map[string]string{"mods/a.jar": "aaaa", "mods/b.jar.disabled": "bb", "resourcepacks/c.zip": "c", "config/a.jar": "aaaa", "mods/notes.txt": "n"} {
			if err := core.WriteFile(filepath.Join(d.GameDir(in.ID), name), []byte(text)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, want := range []int64{0, 7} {
		j := &Job{}
		j.Expect(Shareable(d, ids[i]))
		if saved, err := Share(t.Context(), d, ids[i], j); err != nil || saved != want {
			t.Errorf("%s: saved %d, %v", ids[i], saved, err)
		}
	}
	for name, want := range map[string]bool{"mods/a.jar": true, "mods/b.jar.disabled": true, "resourcepacks/c.zip": true, "config/a.jar": false, "mods/notes.txt": false} {
		oneFile(t, filepath.Join(games[0], name), filepath.Join(games[1], name), want)
	}

	// Removing it from one leaves the other alone.
	list, err := List(d, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list {
		if it.File == "a.jar" {
			if err := Remove(d, ids[0], it); err != nil {
				t.Fatal(err)
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(games[1], "mods", "a.jar")); err != nil || string(data) != "aaaa" {
		t.Errorf("has %q, %v", data, err)
	}
	trash, _ := d.ListTrash()
	if len(trash) != 1 || d.Purge(trash[0]) != nil {
		t.Errorf("trash %+v", trash)
	}
	if err := os.Remove(filepath.Join(games[1], "mods", "a.jar")); err != nil {
		t.Fatal(err)
	}
	d.Collect()
	if n := core.Size(d.Store()); n != 3 {
		t.Errorf("the store has %d bytes", n)
	}
}
