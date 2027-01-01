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

// Most pixels get fewer rays than asked for. The picture must stay close to
// the one that takes all of them.
func TestFewerRaysLookTheSame(t *testing.T) {
	const width, height, samples = 160, 90, 3
	for _, id := range []string{"agave", "frost"} { // thin plants, and night with stars
		s, _ := Get(id).variant(3)
		w := newWorld(3)
		cam := s.build(w)
		w.measure()
		p := newPainter(w, &s)
		ray := cam.rays(width, height, samples)
		sum, far := 0, 0
		for i, got := range p.paint(cam, width, height, samples) {
			var all vec
			for k := range samples {
				d := ray(i%width, i/width, k)
				var c vec
				if h, ok := p.trace(cam.at, d, 0, 400); ok {
					c, _, _ = p.shade(cam.at, d, h, false)
				} else {
					c = p.sky(cam.at, d)
				}
				all = all.add(limit(c))
			}
			all = all.scale(s.exposure / samples)
			got = got.scale(s.exposure)
			worst := 0
			for _, v := range [3][2]float64{{all.x, got.x}, {all.y, got.y}, {all.z, got.z}} {
				d := int(tone(v[0])) - int(tone(v[1]))
				sum += max(d, -d)
				worst = max(worst, d, -d)
			}
			if worst > 24 {
				far++
			}
		}
		w.free()
		mean, share := float64(sum)/(width*height*3), float64(far)/(width*height)
		t.Logf("%s: mean error %.2f, %.2f%% of pixels far off", id, mean, share*100)
		if mean > 1.2 || share > 0.008 {
			t.Errorf("%s: mean error %.2f, %.2f%% of pixels far off", id, mean, share*100)
		}
	}
}

func BenchmarkRender(b *testing.B) {
	run := func(s *Scene, width, height int) {
		b.Run(fmt.Sprintf("%s-%d", s.ID, width), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Render(s, 1, width, height, 3)
			}
		})
	}
	for i := range All {
		run(&All[i], 320, 180)
	}
	run(&All[0], 800, 450)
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
