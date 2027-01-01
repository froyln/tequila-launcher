package themes

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/froyln/tequila-launcher/internal/core"
)

const good = `{"format":1,"id":"test-one","name":"Test\none","author":"Beans","version":2,
	"colors":{"window":"#101010","panel":"#202020","field":"#282828","button":"#404040","dialog":"#242424","shade":"#000000",
		"text":"#ffffff","muted":"#b0b0b0","accent":"#ffbe3b","onAccent":"#201000","danger":"#b93a34","error":"#ffa79c"},
	"corners":{"controls":0,"cards":4},"buttons":"raised","font":"pixel","opacity":0.9,
	"background":{"picture":"background.png","tile":true,"scale":4,"dim":0.5},"layout":{"tabs":"left"}}`

func picture(t *testing.T, side int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func packed(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(text))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestParse(t *testing.T) {
	got, err := Parse([]byte(good))
	if err != nil || got.Name != "Test one" || got.Colors.Accent != (Color{255, 190, 59, 255}) || got.Background.Scale != 4 {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, change := range [][2]string{
		{`"test-one"`, `"../one"`}, {`"test-one"`, `"con"`}, {`"test-one"`, `""`}, {`"format":1`, `"format":2`}, {`"version":2`, `"version":0`},
		{`"#ffbe3b"`, `"gold"`}, {`"danger":"#b93a34",`, ``}, {`"raised"`, `"round"`}, {`"pixel"`, `"/etc/font"`}, {`"controls":0`, `"controls":900`},
		{`0.9`, `0`}, {`"background.png"`, `"../../secret.png"`}, {`"scale":4`, `"scale":-4`}, {`"dim":0.5`, `"dim":7`}, {`"left"`, `"below"`},
		{`"text":"#ffffff"`, `"text":"#303030"`}, // nobody could read that
	} {
		if text := strings.Replace(good, change[0], change[1], 1); text == good {
			t.Errorf("%s is not in the example", change[0])
		} else if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("accepted %s", change[1])
		}
	}
}

func TestImport(t *testing.T) {
	d := core.Dir(t.TempDir())
	pic := string(picture(t, 8))
	for _, files := range []map[string]string{
		{"readme.txt": "x"}, {"theme.json": good}, {"theme.json": good, "background.png": "not a picture"}, {"a/b/theme.json": good, "background.png": pic},
	} {
		if _, err := Import(d, packed(t, files)); err == nil {
			t.Errorf("accepted %d files without what is needed", len(files))
		}
	}
	if len(List(d)) != 0 {
		t.Error("a theme with something missing counts as installed")
	}
	got, err := Import(d, packed(t, map[string]string{"one/theme.json": good, "one/background.png": pic, "../../evil.sh": "x", "one/run.sh": "x"}))
	if err != nil || got.ID != "test-one" {
		t.Fatalf("got %+v, %v", got, err)
	}
	var found []string
	filepath.WalkDir(string(d), func(path string, e os.DirEntry, _ error) error {
		if !e.IsDir() {
			found = append(found, e.Name())
		}
		return nil
	})
	if strings.Join(found, " ") != "background.png theme.json" {
		t.Errorf("it left %q", found)
	}
	data, err := Picture(d, got)
	if err != nil {
		t.Fatal(err)
	}
	// What is given to others can be imported by them.
	file, err := Export(got, data)
	if err != nil {
		t.Fatal(err)
	}
	other := core.Dir(t.TempDir())
	if back, err := Import(other, file); err != nil || back.Colors != got.Colors || *back.Background != *got.Background || len(List(other)) != 1 {
		t.Errorf("came back as %+v, %v", back, err)
	}
	if err := Remove(d, "test-one"); err != nil || len(List(d)) != 0 {
		t.Error("it is still there", err)
	}
	if Remove(d, "..") == nil {
		t.Error("removed something that is not a theme")
	}
}

func TestStore(t *testing.T) {
	pic := picture(t, 8)
	files := map[string][]byte{"/themes/test-one/theme.json": []byte(good), "/themes/test-one/background.png": pic}
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	index, err := json.Marshal(map[string]any{"themes": []any{
		map[string]any{"theme": json.RawMessage(good), "files": map[string]string{"theme.json": sum([]byte(good)), "background.png": sum(pic)}},
		map[string]any{"theme": map[string]any{"format": 99}}, // for a newer launcher
	}})
	if err != nil {
		t.Fatal(err)
	}
	files["/index.json"] = index
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if data, ok := files[r.URL.Path]; ok {
			w.Write(data)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	defer func(old string) { storeURL = old }(storeURL)
	storeURL = srv.URL + "/"
	list, err := Offers(t.Context())
	if err != nil || len(list) != 1 || list[0].Name != "Test one" {
		t.Fatalf("got %+v, %v", list, err)
	}
	d := core.Dir(t.TempDir())
	if _, err := Install(t.Context(), d, list[0]); err != nil || len(List(d)) != 1 {
		t.Fatal("not installed", err)
	}
	// Something else than what the list promised is not taken.
	files["/themes/test-one/background.png"] = picture(t, 9)
	other := core.Dir(t.TempDir())
	if _, err := Install(t.Context(), other, list[0]); err == nil || len(List(other)) != 0 {
		t.Error("took a file that is not the one in the list", err)
	}
}

func TestIndex(t *testing.T) {
	folder := t.TempDir()
	write := func(name string, data []byte) {
		if err := core.WriteFile(filepath.Join(folder, name), data); err != nil {
			t.Fatal(err)
		}
	}
	write("test-one/theme.json", []byte(good))
	if _, err := Index(folder); err == nil {
		t.Error("accepted a theme without its picture")
	}
	write("test-one/background.png", picture(t, 8))
	data, err := Index(folder)
	if err != nil {
		t.Fatal(err)
	}
	// The launcher can read what comes out.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.json" {
			w.Write(data)
			return
		}
		http.ServeFile(w, r, filepath.Join(folder, strings.TrimPrefix(r.URL.Path, "/themes/")))
	}))
	defer srv.Close()
	defer func(old string) { storeURL = old }(storeURL)
	storeURL = srv.URL + "/"
	list, err := Offers(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if _, err := Install(t.Context(), core.Dir(t.TempDir()), list[0]); err != nil {
		t.Error(err)
	}
	write("test-one/run.sh", []byte("x"))
	if _, err := Index(folder); err == nil {
		t.Error("accepted a file that is not part of a theme")
	}
}

// The real store, with everything that it has.
func TestLiveStore(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	list, err := Offers(t.Context())
	if err != nil || len(list) == 0 {
		t.Fatal(list, err)
	}
	d := core.Dir(t.TempDir())
	for _, o := range list {
		if _, err := Install(t.Context(), d, o); err != nil {
			t.Errorf("%s: %v", o.ID, err)
		}
		t.Log(o.Name)
	}
	if len(List(d)) != len(list) {
		t.Error("some are missing")
	}
}
