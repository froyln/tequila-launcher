package mods

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/modrinth"
)

func TestExport(t *testing.T) {
	d, s := core.Dir(t.TempDir()), newPackSite(t)
	in, err := d.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 2048})
	if err != nil {
		t.Fatal(err)
	}
	game := d.GameDir(in.ID)
	files := map[string]string{"mods/a.jar": "a", "mods/off.jar.disabled": "off", "mods/mine.jar": "mine", "mods/second.jar": "second",
		"resourcepacks/look.zip": "look", "config/deep/b.toml": "b", "options.txt": "private", "saves/World/level.dat": "w", "logs/latest.log": "l"}
	for name, text := range files {
		if err := core.WriteFile(filepath.Join(game, name), []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(d.Trash(), filepath.Join(game, "config", "link")); err != nil {
		t.Log(err) // Windows only lets some people do it
	}
	offer := func(text, first string) {
		s.files["/"+text] = []byte(text)
		s.found[hashOf(text)] = content.Found{Version: content.Version{File: content.File{URL: s.url + "/" + text, SHA1: hashOf(first), SHA512: strings.Repeat("0", 128)}}}
	}
	offer("a", "a")
	offer("off", "off")
	offer("look", "look")
	offer("second", "another file of that version")

	parts, err := Parts(d, in.ID)
	if err != nil {
		t.Fatal(err)
	}
	var names, usual []string
	for _, p := range parts {
		names = append(names, p.Name)
		if p.Shared() {
			usual = append(usual, p.Name)
		}
	}
	if !slices.Equal(names, []string{"mods", "resourcepacks", "config", "logs", "options.txt", "saves"}) || !slices.Equal(usual, names[:3]) {
		t.Fatalf("got %q, usual %q", names, usual)
	}
	if parts[0].Files != 4 || parts[0].Bytes != 14 || parts[2].Files != 1 {
		t.Errorf("got %+v", parts)
	}

	file := filepath.Join(game, "config", "out.mrpack") // even in a folder that is exported
	export := func(ctx context.Context, e Export, site Describer) ([]string, *Job, error) {
		t.Helper()
		out, err := os.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		j := &Job{}
		inside, err := ExportPack(ctx, d, site, e, out, j)
		return inside, j, err
	}
	e := Export{Instance: in, LoaderVersion: "0.18.5", Name: "My pack", Version: "1.2", Parts: usual}
	inside, j, err := export(t.Context(), e, s)
	if err != nil || !slices.Equal(inside, []string{"mine.jar", "second.jar"}) || j.Part() != 1 {
		t.Fatalf("inside %q, %v, %v", inside, j.Part(), err)
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	names = nil
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	z.Close()
	if want := []string{"modrinth.index.json", "overrides/mods/mine.jar", "overrides/mods/second.jar", "overrides/config/deep/b.toml"}; !slices.Equal(names, want) {
		t.Errorf("has %q", names)
	}

	// It can be installed again.
	p, err := ReadPackFile(file)
	if err != nil || p.Title != "My pack" || p.version != "1.2" || p.Pack.LoaderVersion != "0.18.5" {
		t.Fatalf("%+v, %v", p, err)
	}
	again, _, err := InstallPackFile(t.Context(), d, []content.Source{named{s, "Modrinth"}}, p, 2048, &Job{})
	if err != nil || again.GameVersion != in.GameVersion || again.Loader != in.Loader {
		t.Fatalf("%+v, %v", again, err)
	}
	want := map[string]string{}
	for name, text := range files {
		if folder, _, _ := strings.Cut(name, "/"); slices.Contains(usual, folder) {
			want[name] = text
		}
	}
	same(t, tree(t, d, again.ID), want)

	// Without an answer nothing is known, which must not make a huge pack.
	if _, _, err := export(t.Context(), e, silent{}); err == nil {
		t.Error("made a pack without knowing what to link")
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := export(stopped, e, s); !errors.Is(err, context.Canceled) {
		t.Errorf("not stopped: %v", err)
	}
	e.Instance.Loader = core.Ornithe
	if _, _, err := export(t.Context(), e, s); err == nil {
		t.Error("made a pack that cannot say what it needs")
	}
}

type silent struct{}

func (silent) Lookup(context.Context, []string) (map[string]content.Found, error) {
	return nil, errors.New("no network")
}

func TestPackFileName(t *testing.T) {
	for name, want := range map[string]string{"Bob's: pack?": "Bob's pack 1.0.mrpack", "../../x": "x 1.0.mrpack", "a\x00\nb": "ab 1.0.mrpack"} {
		if got := PackFileName(name, "1.0"); got != want {
			t.Errorf("%q: got %q", name, got)
		}
	}
	if got := PackFileName("?", ""); got != "modpack.mrpack" {
		t.Errorf("got %q", got)
	}
}

// TestRealExport exports a real instance and compares the pack with its files.
// It downloads nothing.
func TestRealExport(t *testing.T) {
	what := strings.Split(os.Getenv("TEQUILA_EXPORT"), ",")
	if len(what) != 3 {
		t.Skip("set TEQUILA_EXPORT to a data folder, an instance and the version of its loader, with commas between, to use the network")
	}
	d, id, version := core.Dir(what[0]), what[1], what[2]
	var in core.Instance
	if err := core.ReadJSON(filepath.Join(d.InstanceDir(id), "instance.json"), &in); err != nil {
		t.Fatal(err)
	}
	in.ID = id
	parts, err := Parts(d, id)
	if err != nil {
		t.Fatal(err)
	}
	var usual []string
	for _, p := range parts {
		t.Logf("%+v", p)
		if p.Shared() {
			usual = append(usual, p.Name)
		}
	}
	file := os.Getenv("TEQUILA_EXPORT_TO")
	if file == "" {
		file = filepath.Join(t.TempDir(), "real.mrpack")
	}
	out, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	inside, err := ExportPack(t.Context(), d, modrinth.Client{}, Export{in, version, in.Name, "1.0.0", usual}, out, &Job{})
	if err := errors.Join(err, out.Close()); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(file)
	t.Logf("%d bytes, inside %q", info.Size(), inside)
	p, err := ReadPackFile(file)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	f, err := z.Open("modrinth.index.json")
	if err != nil {
		t.Fatal(err)
	}
	var index packIndex
	if err := json.NewDecoder(f).Decode(&index); err != nil {
		t.Fatal(err)
	}
	got, want := map[string]string{}, map[string]string{}
	for _, f := range index.Files {
		got[f.Path] = f.Hashes["sha512"]
	}
	for _, f := range z.File {
		if name, ok := strings.CutPrefix(f.Name, "overrides/"); ok {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			got[name] = fmt.Sprintf("%x", sha512.Sum512(data))
		}
	}
	for _, part := range usual {
		err := walk(d.GameDir(id), part, func(name string, _ fs.FileInfo) error {
			data, err := os.ReadFile(filepath.Join(d.GameDir(id), filepath.FromSlash(name)))
			want[name] = fmt.Sprintf("%x", sha512.Sum512(data))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	same(t, got, want)
	t.Logf("%s: %d files, %d of them links", p.Title, len(got), len(index.Files))
}
