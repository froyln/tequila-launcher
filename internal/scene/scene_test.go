package scene

import (
	"bytes"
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
