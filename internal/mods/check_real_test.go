package mods

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/core"
)

// TestRealCheck reads the mods of real instances, which are not changed. Each
// is a game folder with the version, the loader and its version, as in
// TEQUILA_CHECK="/path/minecraft,1.21.1,fabric,0.18.5;..."
func TestRealCheck(t *testing.T) {
	all := os.Getenv("TEQUILA_CHECK")
	if all == "" {
		t.Skip("set TEQUILA_CHECK to look at real instances")
	}
	for _, one := range strings.Split(all, ";") {
		p := strings.Split(one, ",")
		d := core.Dir(t.TempDir())
		in := core.Instance{ID: "real", Name: "Real", GameVersion: p[1], Loader: core.Loader(p[2]), LoaderVersion: p[3]}
		if err := os.MkdirAll(d.InstanceDir(in.ID), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(p[0], d.GameDir(in.ID)); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		list, err := Check(t.Context(), d, in)
		first := time.Since(start)
		start = time.Now()
		if _, err := Check(t.Context(), d, in); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d problems, %v, %v, then %v", filepath.Base(filepath.Dir(p[0])), len(list), err, first, time.Since(start))
		for _, p := range list {
			t.Log("  ", p.Text)
		}
	}
}
