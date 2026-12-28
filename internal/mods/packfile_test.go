package mods

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/modrinth"
)

// named is the test site under the name of a real one.
type named struct {
	*packSite
	name string
}

func (n named) Name() string { return n.name }

func TestPackFile(t *testing.T) {
	d, s := core.Dir(t.TempDir()), newPackSite(t)
	sites := []content.Source{named{s, "Modrinth"}, named{s, "CurseForge"}}
	file := filepath.Join(t.TempDir(), "my  pack #1.zip")
	save := func(parts ...string) {
		s.archive(parts...)
		if err := os.WriteFile(file, s.files["/pack"], 0o644); err != nil {
			t.Fatal(err)
		}
	}
	install := func() core.Instance {
		t.Helper()
		p, err := ReadPackFile(file)
		if err != nil {
			t.Fatal(err)
		}
		in, _, err := InstallPackFile(t.Context(), d, sites, p, 2048, &Job{})
		if err != nil {
			t.Fatal(err)
		}
		return in
	}

	s.files["/a.jar"] = []byte("a")
	index := `{"formatVersion":1,"game":"minecraft","name":"Bob's\n pack","versionId":"3","files":[{"path":"mods/a.jar","hashes":{"sha1":"` + hashOf("a") + `"},"downloads":["` + s.url + `/a.jar"],"fileSize":1}],"dependencies":{"minecraft":"1.21.1","fabric-loader":"0.18.5"}}`
	save("modrinth.index.json", index, "overrides/options.txt", "x")
	in := install()
	if in.Name != "Bob's pack" || in.GameVersion != "1.21.1" || in.Loader != core.Fabric {
		t.Errorf("made %+v", in)
	}
	same(t, tree(t, d, in.ID), map[string]string{"mods/a.jar": "a", "options.txt": "x"})
	if p := PackOf(d, in.ID); p != nil {
		t.Errorf("an unknown pack can be updated: %+v", p)
	}

	// The site knows this one.
	s.found[hashOf(string(s.files["/pack"]))] = content.Found{Kind: content.Modpack, Project: content.Project{ID: "P", Title: "Known"}, Version: content.Version{ID: "v3", Name: "Known 3"}}
	in = install()
	if p := PackOf(d, in.ID); in.Name != "Known" || p == nil || p.Project.ID != "P" || p.Version.ID != "v3" || p.Site != "Modrinth" {
		t.Errorf("made %+v of %+v", in, p)
	}

	s.found["1"] = content.Found{Kind: content.Mod, Project: content.Project{ID: "9"}, Version: content.Version{ID: "1", File: content.File{URL: s.url + "/a.jar", Name: "a.jar", SHA1: hashOf("a"), Size: 1}}}
	save("manifest.json", `{"minecraft":{"version":"1.20.1","modLoaders":[{"id":"forge-47.2.0"}]},"files":[{"projectID":9,"fileID":1}]}`)
	if in = install(); in.Name != "my pack #1" || in.Loader != core.Forge {
		t.Errorf("made %+v", in)
	}
	same(t, tree(t, d, in.ID), map[string]string{"mods/a.jar": "a"})

	before, _ := d.ListInstances()
	for what, parts := range map[string][]string{
		"another zip": {"readme.txt", "x"}, "a data pack": {"pack.mcmeta", "{}"}, "another manifest": {"manifest.json", `{"name":"extension"}`},
		"no game": {"modrinth.index.json", `{"formatVersion":1,"game":"minecraft","files":[]}`},
	} {
		save(parts...)
		if _, err := ReadPackFile(file); err != errPack {
			t.Errorf("%s: %v", what, err)
		}
	}
	save("Mine/mmc-pack.json", "{}", "Mine/instance.cfg", "")
	if _, err := ReadPackFile(file); err == nil || !strings.Contains(err.Error(), "Prism") {
		t.Errorf("an instance of Prism: %v", err)
	}
	if err := os.WriteFile(file, []byte("no zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPackFile(file); err != errPack {
		t.Errorf("no zip: %v", err)
	}
	// A file that leads out of the instance is refused here as well.
	save("modrinth.index.json", index, "overrides/../../evil", "x")
	p, err := ReadPackFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := InstallPackFile(t.Context(), d, sites, p, 2048, &Job{}); err == nil {
		t.Error("wrote outside")
	}
	if after, _ := d.ListInstances(); len(after) != len(before) {
		t.Errorf("left %d instances", len(after)-len(before))
	}
}

// TestRealPackFile reads a real pack and asks Modrinth which one it is.
func TestRealPackFile(t *testing.T) {
	file := os.Getenv("TEQUILA_PACK")
	if file == "" {
		t.Skip("set TEQUILA_PACK to a .mrpack file from Modrinth to use the network")
	}
	p, err := ReadPackFile(file)
	if err != nil || len(p.Pack.Files) == 0 {
		t.Fatal(p, err)
	}
	sum, _ := hashFile(file)
	found, err := modrinth.Client{}.Lookup(t.Context(), []string{sum})
	if err != nil || found[sum].Kind != content.Modpack || found[sum].Project.Title != p.Title {
		t.Errorf("%s is %+v, %v", p.Title, found[sum], err)
	}
	t.Log(p.Title, p.version, found[sum].Version.Name)
}
