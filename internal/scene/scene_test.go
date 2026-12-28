package scene

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRepeatable(t *testing.T) {
	for i := range All {
		s := &All[i]
		a, b := Render(s, 7, 64, 36, 1), Render(s, 7, 64, 36, 1)
		if !bytes.Equal(a.Pix, b.Pix) {
			t.Errorf("%s: the same seed gave two pictures", s.ID)
		}
		if bytes.Equal(a.Pix, Render(s, 8, 64, 36, 1).Pix) {
			t.Errorf("%s: the seed has no effect", s.ID)
		}
	}
	if Get("unknown") != &All[0] {
		t.Error("an unknown scene should fall back to the first")
	}
}

// The island under the spire peaks at 35, so its crystal must end near 66. A
// higher one means the spire was built on top of a stray island.
func TestSpireStandsOnItsIsland(t *testing.T) {
	for _, seed := range []uint64{1, 77, 4242, 990017, 5, 6, 7, 8, 9, 10, 11, 12} {
		w := newWorld(seed)
		buildIsles(w)
		if top := w.ground(midX+25, 57); top > 68 {
			t.Errorf("seed %d: the spire ends at %d", seed, top)
		}
	}
}

// TestMoods checks that every scene has moods, and saves them if asked to.
func TestMoods(t *testing.T) {
	out := os.Getenv("TEQUILA_SNAPSHOT")
	for i := range All {
		s := &All[i]
		seen := map[string]bool{}
		for seed := uint64(0); len(seen) < len(moods[s.ID]); seed++ {
			if seed > 200 {
				t.Fatalf("%s: %d of %d moods in use", s.ID, len(seen), len(moods[s.ID]))
			}
			n := int(hash(1, 2, 3, seed) * float64(len(moods[s.ID])))
			name := fmt.Sprintf("mood-%s-%d.png", s.ID, n)
			if seen[name] {
				continue
			}
			seen[name] = true
			if out == "" {
				continue
			}
			f, err := os.Create(filepath.Join(out, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, Render(s, seed, 480, 270, 3)); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
		if len(seen) < 3 {
			t.Errorf("%s has too few moods", s.ID)
		}
	}
}

// TestSnapshot saves a picture of every scene.
func TestSnapshot(t *testing.T) {
	out := os.Getenv("TEQUILA_SNAPSHOT")
	if out == "" {
		t.Skip("set TEQUILA_SNAPSHOT to a folder to save pictures")
	}
	for i := range All {
		start := time.Now()
		img := Render(&All[i], 1, 1600, 900, 3)
		t.Logf("%s took %v", All[i].ID, time.Since(start))
		f, err := os.Create(filepath.Join(out, "scene-"+All[i].ID+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}
