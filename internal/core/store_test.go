package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStore(t *testing.T) {
	d, ctx := Dir(t.TempDir()), context.Background()
	put := func(name, text string) (path, sum string) {
		t.Helper()
		path = filepath.Join(string(d), name)
		if err := WriteFile(path, []byte(text)); err != nil {
			t.Fatal(err)
		}
		sum, err := HashFile(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return path, sum
	}
	share := func(path, sum string, want int64) {
		t.Helper()
		if saved, err := d.Share(ctx, path, sum); err != nil || saved != want {
			t.Fatalf("saved %d, %v", saved, err)
		}
	}
	same := func(a, b string, want bool) {
		t.Helper()
		x, err := os.Stat(a)
		y, err2 := os.Stat(b)
		if err != nil || err2 != nil || os.SameFile(x, y) != want {
			t.Errorf("%s and %s: want one file: %v, %v, %v", a, b, want, err, err2)
		}
	}

	a, sum := put("a/mod.jar", "mod")
	b, _ := put("b/other.jar", "mod")
	share(a, sum, 0)
	share(b, sum, 3)
	share(b, sum, 0) // it is already
	same(a, b, true)
	c := filepath.Join(string(d), "c", "mod.jar")
	if !d.Take(ctx, sum, c) {
		t.Fatal("not in the store")
	}
	same(a, c, true)
	if d.Take(ctx, "00", c) || d.Take(ctx, "../../../../../../../../../../../../../..", c) {
		t.Error("took what is no hash")
	}
	if saved := d.Collect(); saved != 6 {
		t.Errorf("saves %d", saved)
	}

	// A file that is replaced by a new one does not change the others.
	put("c/mod.jar", "new")
	if data, _ := os.ReadFile(a); string(data) != "mod" {
		t.Errorf("the change reached another instance: %q", data)
	}

	// Nor is one handed out that was changed in place.
	if err := os.Chmod(a, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a, []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := filepath.Join(string(d), "e.jar")
	if d.Take(ctx, sum, e) {
		t.Error("handed out a changed file")
	}

	// What nobody uses goes.
	f, sum := put("f.jar", "last")
	share(f, sum, 0)
	g, _ := put("g.jar", "last")
	if err := os.Chmod(g, 0o444); err != nil {
		t.Fatal(err)
	}
	share(g, sum, 4) // read-only, as if it came from another store
	if err := os.Remove(g); err != nil {
		t.Fatal(err)
	}
	at, _ := d.stored(sum)
	d.Collect()
	same(f, at, true)
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
	d.Collect()
	if _, err := os.Stat(at); err == nil {
		t.Error("an unused file stays")
	}
}
