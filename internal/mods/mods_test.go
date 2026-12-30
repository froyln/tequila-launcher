package mods

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/modrinth"
)

// site is a small site with fixed projects.
type site struct {
	content.Source
	all map[string][]content.Version
}

func (site) Name() string { return "Test" }
func (s site) Project(_ context.Context, id string) (content.Project, error) {
	return content.Project{ID: id, Title: strings.ToUpper(id)}, nil
}
func (s site) Versions(_ context.Context, id, game, loader string) (list []content.Version, _ error) {
	for _, v := range s.all[id] {
		if slices.Contains(v.GameVersions, game) && (loader == "" || slices.Contains(v.Loaders, loader)) {
			list = append(list, v)
		}
	}
	return list, nil
}

func setup(t *testing.T) (core.Dir, core.Instance, site) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.URL.Path)) }))
	t.Cleanup(srv.Close)
	old := scheme
	scheme = "http://"
	t.Cleanup(func() { scheme = old })
	version := func(id string, day int, loader string, deps ...content.Dependency) content.Version {
		sum := sha1.Sum([]byte("/" + id))
		return content.Version{ID: id, Name: id, Channel: "release", Published: time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC),
			GameVersions: []string{"1.21.1"}, Loaders: []string{loader}, Dependencies: deps,
			File: content.File{URL: srv.URL + "/" + id, Name: id + ".jar", Size: int64(len(id) + 1), SHA1: hex.EncodeToString(sum[:])}}
	}
	need := func(p, v string) content.Dependency {
		return content.Dependency{ProjectID: p, VersionID: v, Required: true}
	}
	beta := version("sodium-3", 9, "fabric")
	beta.Channel = "beta"
	pageOnly := version("shy-1", 1, "fabric")
	pageOnly.File.URL = ""
	outside := version("evil-1", 1, "fabric")
	outside.File.Name = "../evil.jar"
	s := site{all: map[string][]content.Version{
		"sodium": {beta, version("sodium-2", 5, "fabric"), version("sodium-1", 1, "fabric")},
		"api":    {version("api-1", 1, "fabric", need("iris", ""))}, // a circle
		"iris":   {version("iris-1", 6, "fabric", need("sodium", "sodium-1"), need("api", ""), content.Dependency{ProjectID: "extra"})},
		"shy":    {pageOnly},
		"asks":   {version("asks-1", 1, "fabric", need("shy", ""))},
		"evil":   {outside},
		"forge":  {version("forge-1", 1, "forge")},
	}}
	d := core.Dir(t.TempDir())
	in, err := d.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Quilt, MemoryMB: 2048})
	if err != nil {
		t.Fatal(err)
	}
	return d, in, s
}

func want(id string) []Want {
	return []Want{{Kind: content.Mod, Project: content.Project{ID: id, Title: strings.ToUpper(id)}}}
}

// names lists the files in the mods folder.
func names(t *testing.T, d core.Dir, id string) (list []string) {
	files, err := os.ReadDir(filepath.Join(d.GameDir(id), "mods"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, f := range files {
		list = append(list, f.Name())
	}
	return list
}

func TestInstall(t *testing.T) {
	d, in, s := setup(t)
	expect := func(what string, files ...string) {
		t.Helper()
		if got := names(t, d, in.ID); !slices.Equal(got, files) {
			t.Fatalf("%s: %v", what, got)
		}
		if left, _ := filepath.Glob(filepath.Join(d.InstanceDir(in.ID), ".incoming-*")); len(left) > 0 {
			t.Fatalf("%s: left %v", what, left)
		}
	}
	install := func(w []Want) []Item {
		t.Helper()
		var j Job
		got, err := Install(t.Context(), d, s, in, w, &j)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) > 0 && j.Part() != 1 {
			t.Errorf("ended at %v", j.Part())
		}
		return got
	}
	// Quilt also takes what is made for Fabric.
	if got := install(want("iris")); len(got) != 3 {
		t.Fatalf("installed %v", got)
	}
	expect("with what it needs", "api-1.jar", "iris-1.jar", "sodium-1.jar")

	list, err := List(d, in.ID)
	if err != nil || len(list) != 3 || list[2].Title != "SODIUM" || !slices.Equal(list[2].NeededBy(list), []string{"IRIS"}) {
		t.Fatalf("list %+v, %v", list, err)
	}
	if err := Turn(d, in.ID, list[2], false); err != nil {
		t.Fatal(err)
	}
	expect("turned off", "api-1.jar", "iris-1.jar", "sodium-1.jar.disabled")

	found, err := Updates(t.Context(), d, []content.Source{s}, in, list)
	if err != nil || len(found["Test"]) != 1 || found["Test"][0].Version.ID != "sodium-2" {
		t.Fatalf("updates %+v, %v", found, err)
	}
	install(found["Test"])
	expect("an update stays off", "api-1.jar", "iris-1.jar", "sodium-2.jar.disabled")

	install(want("iris"))
	expect("what is needed is turned on and stays new", "api-1.jar", "iris-1.jar", "sodium-2.jar")

	// The copy knows as much as the original.
	twin, err := d.CopyInstance(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := List(d, twin.ID); err != nil || len(list) != 3 || list[0].Title != "API" {
		t.Fatalf("copy %+v, %v", list, err)
	}

	list, _ = List(d, in.ID)
	if err := Remove(d, in.ID, list[1]); err != nil {
		t.Fatal(err)
	}
	expect("removed", "api-1.jar", "sodium-2.jar")
}

func TestRefuse(t *testing.T) {
	d, in, s := setup(t)
	for id, text := range map[string]string{"forge": "FORGE has no version for Quilt 1.21.1", "asks": "only place to download SHY", "evil": "not allowed", "none": "no version"} {
		if _, err := Install(t.Context(), d, s, in, want(id), &Job{}); err == nil || !strings.Contains(err.Error(), text) {
			t.Errorf("%s: %v", id, err)
		}
	}
	bad := s.all["sodium"][1]
	bad.File.SHA1 = strings.Repeat("0", 40)
	w := want("iris")
	w[0].Version = &content.Version{ID: "x", File: s.all["iris"][0].File}
	w = append(w, Want{Kind: content.Mod, Project: content.Project{ID: "sodium", Title: "Sodium"}, Version: &bad})
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, err := Install(ctx, d, s, in, w, &Job{}); err == nil {
		t.Error("a damaged file was accepted")
	}
	if got := names(t, d, in.ID); len(got) > 0 {
		t.Errorf("half an installation is left: %v", got)
	}
	in.Loader = core.Vanilla
	if _, err := Install(t.Context(), d, s, in, want("sodium"), &Job{}); err == nil || !strings.Contains(err.Error(), "no mod loader") {
		t.Errorf("without a loader: %v", err)
	}
}

// TestForeign keeps what the user added by hand.
func TestForeign(t *testing.T) {
	d, in, s := setup(t)
	mods := filepath.Join(d.GameDir(in.ID), "mods")
	if err := os.MkdirAll(mods, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sodium-1.jar", "mine.jar", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(mods, name), []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Install(t.Context(), d, s, in, want("iris"), &Job{}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(mods, "sodium-1.jar")); string(data) != "mine" {
		t.Error("a file of the user was replaced")
	}
	list, err := List(d, in.ID)
	if err != nil || len(list) != 4 || list[2].File != "mine.jar" || list[2].Project != "" {
		t.Errorf("list %+v, %v", list, err)
	}
	// Asked for by name, it is replaced, but not lost.
	w := want("sodium")
	w[0].Version = &s.all["sodium"][2]
	if _, err := Install(t.Context(), d, s, in, w, &Job{}); err != nil {
		t.Fatal(err)
	}
	if kept, _ := os.ReadDir(d.Trash()); len(kept) != 1 {
		t.Errorf("the trash has %v", kept)
	}
}

// TestLive plans with the real site, but downloads nothing.
func TestLive(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	in := core.Instance{GameVersion: "1.21.1", Loader: core.Fabric}
	steps, err := plan(t.Context(), modrinth.Client{}, in, nil, []Want{{Kind: content.Mod, Project: content.Project{ID: "YL57xq9U", Title: "Iris"}}})
	if err != nil || len(steps) < 2 {
		t.Fatalf("got %+v, %v", steps, err)
	}
	for _, s := range steps {
		if err := s.check(); err != nil {
			t.Error(err)
		}
		t.Log(s.project.Title, s.version.Name, s.version.File.Size)
	}
}

// TestClaim makes a change in one instance while another is being worked on.
func TestClaim(t *testing.T) {
	d, in, _ := setup(t)
	if err := core.WriteFile(filepath.Join(d.GameDir(in.ID), "mods", "a.jar"), nil); err != nil {
		t.Fatal(err)
	}
	defer claim(d, "another")()
	done := make(chan error, 1)
	go func() { done <- Turn(d, in.ID, Item{Kind: content.Mod, File: "a.jar"}, false) }()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("waits for another instance")
	}
}
