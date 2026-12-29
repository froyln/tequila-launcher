package mods

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestBlocked installs a mod that needs one which only its page offers.
func TestBlocked(t *testing.T) {
	d, in, s := setup(t)
	var page *WebOnly
	if _, err := Install(t.Context(), d, s, in, want("asks"), &Job{}); !errors.As(err, &page) || len(page.Files) != 1 || page.Files[0].Title != "SHY" {
		t.Fatalf("got %v", err)
	}
	f := Finder{Folder: t.TempDir()}
	at := filepath.Join(f.Folder, "download")
	if err := os.WriteFile(at, []byte("/shy-1"), 0o644); err != nil {
		t.Fatal(err)
	}
	found, err := f.Find(t.Context(), page.Files)
	if err != nil || len(found) != 1 {
		t.Fatalf("found %v, %v", found, err)
	}
	if err := os.WriteFile(at, []byte("/other"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(t.Context(), d, s, in, want("asks"), &Job{Local: found}); err == nil {
		t.Error("took a file that has changed")
	}
	if list, _ := List(d, in.ID); len(list) > 0 {
		t.Errorf("left %+v", list)
	}
	if err := os.WriteFile(at, []byte("/shy-1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if added, err := Install(t.Context(), d, s, in, want("asks"), &Job{Local: found}); err != nil || len(added) != 2 {
		t.Errorf("added %+v, %v", added, err)
	}
}
