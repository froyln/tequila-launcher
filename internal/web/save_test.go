package web

import (
	"crypto/sha1"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSave(t *testing.T) {
	const text = "a piece of the game"
	sum := sha1.Sum([]byte(text))
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case r.URL.Path == "/gone":
			w.WriteHeader(404)
		case r.URL.Path == "/shaky" && calls == 1:
			io.WriteString(w, "a piece of")
		default:
			io.WriteString(w, text)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "deep", "file")
	var got int64
	if err := Save(t.Context(), srv.URL+"/shaky", path, hex.EncodeToString(sum[:]), func(n int64) { got += n }); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != text || got != int64(len(text)) || calls != 2 {
		t.Errorf("got %q, counted %d bytes, %d calls", data, got, calls)
	}
	for _, c := range [][2]string{{"/gone", ""}, {"/file", "0000000000000000000000000000000000000000"}} {
		bad := filepath.Join(dir, "bad", "file")
		if err := Save(t.Context(), srv.URL+c[0], bad, c[1], func(int64) {}); err == nil {
			t.Errorf("%s: no error", c[0])
		}
		if left, _ := os.ReadDir(filepath.Dir(bad)); len(left) > 0 {
			t.Errorf("%s: left %v behind", c[0], left)
		}
	}
}
