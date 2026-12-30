package mods

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/ftb"
	"github.com/froyln/tequila-launcher/internal/modrinth"
)

// packSite serves files from memory and knows two versions.
type packSite struct {
	content.Source
	files map[string][]byte
	found map[string]content.Found
	url   string
}

func (*packSite) Name() string { return "Test" }
func (s *packSite) Lookup(_ context.Context, ids []string) (map[string]content.Found, error) {
	out := map[string]content.Found{}
	for _, id := range ids {
		if f, ok := s.found[id]; ok {
			out[id] = f
		}
	}
	return out, nil
}

func hashOf(data string) string {
	sum := sha1.Sum([]byte(data))
	return hex.EncodeToString(sum[:])
}

func newPackSite(t *testing.T) *packSite {
	s := &packSite{files: map[string][]byte{}, found: map[string]content.Found{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if data, ok := s.files[r.URL.Path]; ok {
			w.Write(data)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	u, _ := url.Parse(srv.URL)
	oldScheme, oldHosts := scheme, packHosts
	scheme, packHosts = "http://", []string{u.Host}
	t.Cleanup(func() { scheme, packHosts = oldScheme, oldHosts })
	return s
}

// archive zips files, given as names and contents in turn, and offers them as a version.
func (s *packSite) archive(parts ...string) content.Version {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(parts); i += 2 {
		w, _ := z.Create(parts[i])
		w.Write([]byte(parts[i+1]))
	}
	z.Close()
	s.files["/pack"] = b.Bytes()
	return content.Version{ID: "p1", Name: "Pack 1", File: content.File{URL: s.url + "/pack", Name: "pack.zip", Size: int64(b.Len()), SHA1: hashOf(b.String())}}
}

// tree lists the files of an instance with what is in them.
func tree(t *testing.T, d core.Dir, id string) map[string]string {
	out := map[string]string{}
	root := d.GameDir(id)
	err := filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		rel, _ := filepath.Rel(root, p)
		out[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(t *testing.T, got, want map[string]string) {
	t.Helper()
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if string(a) != string(b) {
		t.Fatalf("got  %s\nwant %s", a, b)
	}
}

func TestModrinthPack(t *testing.T) {
	d, s := core.Dir(t.TempDir()), newPackSite(t)
	s.files["/data/SOD/versions/v7/sodium.jar"] = []byte("sodium")
	s.files["/any/tiny.jar"] = []byte("tiny")
	s.found[hashOf("sodium")] = content.Found{Kind: content.Mod, Project: content.Project{ID: "SOD", Title: "Sodium"}, Version: content.Version{ID: "v7", Name: "Sodium 7"}}
	entry := func(path, address, body, client string) string {
		return fmt.Sprintf(`{"path":%q,"hashes":{"sha1":%q},"env":{"client":%q},"downloads":["https://evil.example/x",%q],"fileSize":%d}`, path, hashOf(body), client, s.url+address, len(body))
	}
	index := func(files ...string) string {
		return `{"formatVersion":1,"game":"minecraft","name":"P","files":[` + strings.Join(files, ",") + `],"dependencies":{"minecraft":"1.21.1","fabric-loader":"0.18.5"}}`
	}
	good := index(entry("mods/sodium.jar", "/data/SOD/versions/v7/sodium.jar", "sodium", "required"),
		entry("mods/tiny.jar", "/any/tiny.jar", "tiny", "optional"), entry("mods/server.jar", "/none", "x", "unsupported"))
	v := s.archive("modrinth.index.json", good, "overrides/", "", "overrides/options.txt", "a", "overrides/config/x.toml", "b",
		"client-overrides/options.txt", "c", "server-overrides/bad.txt", "d", "overrides/mods/own.jar", "own")
	var j Job
	in, missing, err := InstallPack(t.Context(), d, s, content.Project{ID: "P", Title: "My pack"}, v, 2048, &j)
	if err != nil || len(missing) > 0 {
		t.Fatal(err, missing)
	}
	if in.Name != "My pack" || in.GameVersion != "1.21.1" || in.Loader != core.Fabric || in.LoaderVersion != "0.18.5" || in.MemoryMB != 2048 || j.Part() != 1 {
		t.Errorf("made %+v, progress %v", in, j.Part())
	}
	same(t, tree(t, d, in.ID), map[string]string{"mods/sodium.jar": "sodium", "mods/tiny.jar": "tiny", "mods/own.jar": "own", "options.txt": "c", "config/x.toml": "b"})

	list, err := List(d, in.ID)
	if err != nil || len(list) != 3 || list[1].Title != "Sodium" || list[1].Version != "v7" || !list[0].Pack || !list[1].Pack {
		t.Errorf("list %+v, %v", list, err)
	}
	// What came with a pack keeps its mark, and is not updated on its own.
	if err := Remove(d, in.ID, list[2]); err != nil {
		t.Fatal(err)
	}
	if list, _ = List(d, in.ID); len(list) != 2 || !list[0].Pack {
		t.Errorf("list %+v", list)
	}
	if found, err := Updates(t.Context(), d, []content.Source{s}, in, list); err != nil || len(found) > 0 {
		t.Errorf("updates %v, %v", found, err)
	}
	var r packRecord
	if err := core.ReadJSON(d.PackFile(in.ID), &r); err != nil || r.Version != "p1" || r.Files["options.txt"] != hashOf("c") || r.Files["mods/sodium.jar"] != hashOf("sodium") || len(r.Files) != 5 {
		t.Errorf("record %+v, %v", r, err)
	}
	if twin, err := d.CopyInstance(t.Context(), in); err != nil || core.ReadJSON(d.PackFile(twin.ID), &r) != nil {
		t.Errorf("the copy does not know its pack: %v", err)
	}

	// Nothing of a bad pack may stay, inside or outside.
	for name, v := range map[string]func() content.Version{
		"path": func() content.Version {
			return s.archive("modrinth.index.json", index(entry("../../evil.jar", "/any/tiny.jar", "tiny", "required")))
		},
		"drive": func() content.Version {
			return s.archive("modrinth.index.json", index(entry("C:/evil.jar", "/any/tiny.jar", "tiny", "required")))
		},
		"override": func() content.Version {
			return s.archive("modrinth.index.json", good, "overrides/../../../evil.txt", "x")
		},
		"slashes": func() content.Version { return s.archive("modrinth.index.json", good, `overrides/..\evil.txt`, "x") },
		"host": func() content.Version {
			return s.archive("modrinth.index.json", index(strings.ReplaceAll(entry("mods/a.jar", "/any/tiny.jar", "tiny", "required"), s.url, "https://evil.example")))
		},
		"gone": func() content.Version {
			return s.archive("modrinth.index.json", index(entry("mods/a.jar", "/nowhere", "nobody has it", "required")))
		},
		"kind": func() content.Version { return s.archive("readme.txt", "hello") },
		"no zip": func() content.Version {
			s.files["/pack"] = []byte("no")
			return content.Version{File: content.File{URL: s.url + "/pack"}}
		},
	} {
		before, _ := d.ListInstances()
		if _, _, err := InstallPack(t.Context(), d, s, content.Project{Title: "Bad"}, v(), 2048, &Job{}); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if after, _ := d.ListInstances(); len(after) != len(before) {
			t.Errorf("%s: left an instance", name)
		}
	}
	entries, _ := os.ReadDir(d.Instances())
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || strings.Contains(e.Name(), "evil") {
			t.Errorf("left %s", e.Name())
		}
	}
	left := int64(3)
	s.archive("overrides/big", "12345")
	z, err := zip.NewReader(bytes.NewReader(s.files["/pack"]), int64(len(s.files["/pack"])))
	if err != nil {
		t.Fatal(err)
	}
	if err := unpack(t.Context(), core.Dir(t.TempDir()), z, "overrides", t.TempDir(), map[string]string{}, &left); err == nil {
		t.Error("unpacked more than allowed")
	}
}

func TestCurseForgePack(t *testing.T) {
	d, s := core.Dir(t.TempDir()), newPackSite(t)
	add := func(id string, kind content.Kind, name string, open bool) {
		f := content.Found{Kind: kind, Project: content.Project{ID: "9" + id, Title: "T" + id, Page: "https://www.curseforge.com/x/" + id},
			Version: content.Version{ID: id, File: content.File{Name: name, SHA1: hashOf(name), Size: int64(len(name))}}}
		if open {
			f.Version.File.URL = s.url + "/" + name
			s.files["/"+name] = []byte(name)
		}
		s.found[id] = f
	}
	add("1", content.Mod, "a.jar", true)
	add("2", content.ResourcePack, "b.zip", true)
	add("3", content.Mod, "shy.jar", false)
	add("4", content.Mod, "extra.jar", true)
	v := s.archive("manifest.json", `{"minecraft":{"version":"1.20.1","modLoaders":[{"id":"forge-47.2.0","primary":true}],"recommendedRam":3000},
		"files":[{"projectID":91,"fileID":1,"required":true},{"projectID":92,"fileID":2},{"projectID":93,"fileID":3,"required":true},{"projectID":94,"fileID":4,"required":false},{"projectID":95,"fileID":5}],
		"overrides":"stuff"}`, "stuff/config/a.cfg", "1")
	in, missing, err := InstallPack(t.Context(), d, s, content.Project{ID: "P", Title: "Pack"}, v, 2048, &Job{})
	if err != nil {
		t.Fatal(err)
	}
	if in.Loader != core.Forge || in.LoaderVersion != "47.2.0" || in.MemoryMB != min(3000, core.MemoryLimit()) {
		t.Errorf("made %+v", in)
	}
	same(t, tree(t, d, in.ID), map[string]string{"mods/a.jar": "a.jar", "resourcepacks/b.zip": "b.zip", "mods/extra.jar.disabled": "extra.jar", "config/a.cfg": "1"})
	if len(missing) != 2 || missing[0].Title != "T3" || missing[0].Page != "https://www.curseforge.com/x/3/files/3" || missing[1].Path != "" {
		t.Errorf("missing %+v", missing)
	}
	if left := StillMissing(d, in.ID); len(left) != 1 || left[0].Path != "mods/shy.jar" {
		t.Errorf("still missing %+v", left)
	}
	// The browser gives it another name, after others of the same size.
	f := Finder{Folder: t.TempDir()}
	for name, text := range map[string]string{"shy.jar": "bad.jar", "a.txt": "x"} {
		if err := os.WriteFile(filepath.Join(f.Folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := FillIn(t.Context(), d, in.ID, &f); err != nil || len(left) != 1 {
		t.Errorf("took another file: %+v, %v", left, err)
	}
	right := filepath.Join(f.Folder, "shy (1).jar")
	if err := os.WriteFile(right, []byte("shy.jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	if left, err := FillIn(t.Context(), d, in.ID, &f); err != nil || len(left) > 0 {
		t.Errorf("still missing %+v, %v", left, err)
	}
	if data, _ := os.ReadFile(filepath.Join(d.GameDir(in.ID), "mods", "shy.jar")); string(data) != "shy.jar" {
		t.Errorf("the instance has %q", data)
	}
	if data, _ := os.ReadFile(right); string(data) != "shy.jar" {
		t.Error("the download is gone")
	}
	list, err := List(d, in.ID)
	if i := slices.IndexFunc(list, func(i Item) bool { return i.File == "shy.jar" }); err != nil || i < 0 || !list[i].Pack || list[i].Title != "T3" {
		t.Errorf("list %+v, %v", list, err)
	}

	// A second instance gets it from the first one.
	again, _, err := InstallPack(t.Context(), d, s, content.Project{ID: "P", Title: "Pack"}, v, 2048, &Job{})
	if err != nil {
		t.Fatal(err)
	}
	if left, err := FillIn(t.Context(), d, again.ID, &Finder{Folder: t.TempDir()}); err != nil || len(left) > 0 {
		t.Errorf("still missing %+v, %v", left, err)
	}
}

func TestListedPack(t *testing.T) {
	d, s := core.Dir(t.TempDir()), newPackSite(t)
	s.files["/f"] = []byte("jar")
	s.files["/126/7"] = []byte(fmt.Sprintf(`{"targets":[{"name":"minecraft","version":"1.21.1","type":"game"},{"name":"neoforge","version":"21.1.268","type":"modloader"}],
		"files":[{"path":"./mods/","name":"a.jar","url":%q,"sha1":%q,"size":3},{"path":"./","name":"srv.txt","url":%q,"serveronly":true},{"path":"./mods","name":"b.jar","url":"","curseforge":{"project":"5"}}]}`,
		s.url+"/f", hashOf("jar"), s.url+"/f"))
	in, missing, err := InstallPack(t.Context(), d, ftb.Client{BaseURL: s.url}, content.Project{ID: "126", Title: "Pack"}, content.Version{ID: "7"}, 2048, &Job{})
	if err != nil || in.Loader != core.NeoForge || in.LoaderVersion != "21.1.268" {
		t.Fatal(in, err)
	}
	same(t, tree(t, d, in.ID), map[string]string{"mods/a.jar": "jar"})
	if len(missing) != 1 || !strings.HasSuffix(missing[0].Page, "/projects/5") {
		t.Errorf("missing %+v", missing)
	}
	// Cancelling leaves nothing behind.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := InstallPack(ctx, d, ftb.Client{BaseURL: s.url}, content.Project{ID: "126", Title: "Pack"}, content.Version{ID: "7"}, 2048, &Job{}); err == nil {
		t.Error("cancelled, but installed")
	}
	entries, _ := os.ReadDir(d.Instances())
	if len(entries) != 1 {
		t.Errorf("left %v", entries)
	}
}

// TestLiveLookup asks for files of a real pack, some with old addresses.
func TestLiveLookup(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	// Iris, Better Grassify and one that does not exist
	keys := []string{"6776c0340845887477bfa463acc736ce7fcb6de5", "f006203d16fe3d516dbc822b5616427f834725db", strings.Repeat("0", 40)}
	found, err := modrinth.Client{}.Lookup(t.Context(), keys)
	if err != nil || len(found) != 2 || found[keys[0]].Project.Title != "Iris Shaders" || found[keys[1]].Kind != content.Mod {
		t.Fatalf("got %+v, %v", found, err)
	}
}

// TestLivePack reads the list of a real pack, but downloads none of its files.
func TestLivePack(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	p, err := ftb.Client{}.Pack(t.Context(), "126", "100678")
	if err != nil || p.GameVersion != "1.21.1" || p.Loader != "neoforge" || len(p.Files) < 1000 || p.MemoryMB == 0 {
		t.Fatalf("%d files for %s %s %s, %v", len(p.Files), p.GameVersion, p.Loader, p.LoaderVersion, err)
	}
	for _, f := range p.Files {
		if !allowed(f.Path) || f.File.URL != "" && (len(f.File.SHA1) != 40 || !strings.HasPrefix(f.File.URL, "https://")) {
			t.Errorf("%+v", f)
		}
	}
}
