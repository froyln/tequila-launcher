package launch

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/froyln/tequila-launcher/internal/core"
)

// TestJava installs a small Java over what another release left behind.
func TestJava(t *testing.T) {
	program := javaProgram("")
	hash := func(s string) string { sum := sha1.Sum([]byte(s)); return hex.EncodeToString(sum[:]) }
	var srv *httptest.Server
	list := func() string {
		return fmt.Sprintf(`{"files":{%q:{"type":"file","executable":true,"downloads":{"raw":{"url":%q,"sha1":%q,"size":3}}}}}`,
			filepath.ToSlash(program), srv.URL+"/java", hash("new"))
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/all":
			fmt.Fprintf(w, `{%q:{"test":[{"manifest":{"url":%q,"sha1":%q}}]}}`, platforms()[0], srv.URL+"/list", hash(list()))
		case "/list":
			fmt.Fprint(w, list())
		case "/java":
			fmt.Fprint(w, "new")
		}
	}))
	defer srv.Close()
	defer func(old string) { runtimesURL = old }(runtimesURL)
	runtimesURL = srv.URL + "/all"

	d := core.Dir(t.TempDir())
	old := filepath.Join(javas(d), "test", program)
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := java(t.Context(), d, "test", &Progress{})
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(got); string(data) != "new" {
		t.Errorf("Java is %q", data)
	}
}
