package mods

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
)

// TestVersionFolder covers mods in the folder that old loaders have for each
// version of the game, and those of LiteLoader.
func TestVersionFolder(t *testing.T) {
	d := core.Dir(t.TempDir())
	in, err := d.CreateInstance(core.Instance{Name: "Lite", GameVersion: "1.12.2", Loader: core.LiteLoader, MemoryMB: 2048})
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(d.GameDir(in.ID), "mods")
	for _, name := range []string{"a.litemod", "1.12.2/b.litemod", "1.12.2/c.jar.disabled", "1.12.2/readme.txt", "1.7.10/old.litemod"} {
		if err := core.WriteFile(filepath.Join(folder, filepath.FromSlash(name)), []byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	list, err := List(d, in.ID)
	if err != nil || len(list) != 3 || list[0].Name() != "a.litemod" || list[1].Name() != "b.litemod" || list[1].File != "1.12.2/b.litemod" || !list[2].Off {
		t.Fatalf("%+v, %v", list, err)
	}
	if n, _ := d.Contents(in.ID); n != 2 {
		t.Errorf("counts %d mods", n)
	}
	if err := Turn(d, in.ID, list[1], false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folder, "1.12.2", "b.litemod.disabled")); err != nil {
		t.Error(err)
	}
	if err := Remove(d, in.ID, list[2]); err != nil {
		t.Error(err)
	}
	items, err := Identify(t.Context(), mockDescriber{}, in, d.GameDir(in.ID))
	if err != nil || len(items) != 2 || items[1].File != "1.12.2/b.litemod" {
		t.Errorf("identified %+v, %v", items, err)
	}
	// Others do not look there.
	in.Loader = core.Fabric
	if err := d.SaveInstance(in); err != nil {
		t.Fatal(err)
	}
	if list, err = List(d, in.ID); err != nil || len(list) != 1 {
		t.Errorf("Fabric has %+v, %v", list, err)
	}
	if !usable(content.Mod, "x.LiteMod") || usable(content.Shader, "x.litemod") {
		t.Error("wrong kinds of files")
	}
}

type mockDescriber struct{}

func (mockDescriber) Lookup(_ context.Context, hashes []string) (map[string]content.Found, error) {
	found := map[string]content.Found{}
	for _, h := range hashes {
		found[h] = content.Found{Kind: content.Mod, Project: content.Project{ID: h, Title: h}}
	}
	return found, nil
}
