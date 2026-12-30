package mods

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
)

// hashSite also knows what files are by their SHA-1.
type hashSite struct{ bulkSite }

func (s hashSite) Lookup(_ context.Context, hashes []string) (map[string]content.Found, error) {
	if s.down {
		return nil, errors.New("down")
	}
	found := map[string]content.Found{}
	for id, list := range s.all {
		for _, v := range list {
			for _, h := range hashes {
				if v.File.SHA1 == h {
					found[h] = content.Found{Kind: content.Mod, Project: content.Project{ID: id, Title: id}, Version: v}
				}
			}
		}
	}
	return found, nil
}

// byID is a site like CurseForge, which must not be asked for hashes.
type byID struct {
	content.Source
	t *testing.T
}

func (byID) Name() string { return "IDs" }
func (s byID) Lookup(context.Context, []string) (map[string]content.Found, error) {
	s.t.Error("asked for hashes")
	return nil, nil
}

// TestRecognize updates a mod that the user has put into the folder.
func TestRecognize(t *testing.T) {
	d, in, small := setup(t)
	put := func(name, body string) {
		t.Helper()
		if err := core.WriteFile(filepath.Join(d.GameDir(in.ID), "mods", name), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	put("renamed.jar.disabled", "/sodium-1") // what the site serves for that version
	put("mine.jar", "mine")
	put("fetched.jar", "/iris-1")
	put("packed.jar", "/api-1")
	if err := errors.Join(core.WriteJSON(d.PackFile(in.ID), packRecord{Missing: []Missing{{Path: "mods/fetched.jar"}}}),
		save(d, in.ID, []Item{{Kind: content.Mod, File: "packed.jar", Pack: true}})); err != nil {
		t.Fatal(err)
	}
	look := func(down bool) ([]Item, []content.Source, error) {
		sources := []content.Source{byID{t: t}, hashSite{bulkSite{small, down, make(chan string, 9)}}}
		list, err := Recognize(t.Context(), d, sources, in)
		return list, sources, err
	}
	if list, _, err := look(true); err == nil || len(list) != 4 {
		t.Errorf("without an answer: %+v, %v", list, err)
	}
	list, sources, err := look(false)
	if err != nil || len(list) != 4 {
		t.Fatalf("got %+v, %v", list, err)
	}
	saved, err := List(d, in.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, all := range [][]Item{list, saved} {
		for _, i := range all {
			if want := map[string]string{"renamed.jar": "sodium"}[i.File]; i.Project != want || i.Off != (want != "") || i.Pack != (i.File == "packed.jar") {
				t.Errorf("recognized %+v", i)
			}
		}
	}

	found, err := Updates(t.Context(), d, sources, in, list)
	if err != nil || len(found) != 1 || len(found["Test"]) != 1 {
		t.Fatalf("updates %+v, %v", found, err)
	}
	if _, err := Install(t.Context(), d, small, in, found["Test"], &Job{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d.GameDir(in.ID), "mods", "sodium-2.jar.disabled")); err != nil {
		t.Error(err)
	}
	if got := names(t, d, in.ID); len(got) != 4 {
		t.Errorf("has %v", got)
	}
}
