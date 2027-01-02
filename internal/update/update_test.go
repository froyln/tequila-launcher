package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const number = "9.9.9"

// The tests themselves are the launcher here: the new one that tells its
// version, and the old one that replaces itself while it runs.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(number)
		return
	}
	if url := os.Getenv("UPDATE_FROM"); url != "" {
		latestURL = url
		r, err := Newest(context.Background())
		if err == nil {
			err = Install(context.Background(), r, func(int64) {})
		}
		fmt.Println("result:", Possible(), err)
		return
	}
	os.Exit(m.Run())
}

// pack makes the file of a release for this system.
func pack(t *testing.T, program []byte) []byte {
	var out bytes.Buffer
	var err error
	switch runtime.GOOS {
	case "windows":
		return program
	case "darwin":
		z := zip.NewWriter(&out)
		h := &zip.FileHeader{Name: "Tequila.app/Contents/MacOS/" + name, Method: zip.Deflate}
		h.SetMode(0o755)
		w, e := z.CreateHeader(h)
		if e != nil {
			t.Fatal(e)
		}
		_, err = w.Write(program)
		z.Close()
	default:
		g := gzip.NewWriter(&out)
		w := tar.NewWriter(g)
		if err := w.WriteHeader(&tar.Header{Name: name + "/bin/" + name, Mode: 0o755, Size: int64(len(program)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, err = w.Write(program)
		w.Close()
		g.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestUpdate(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	good := pack(t, program)
	for _, c := range []struct {
		name, version string
		file          []byte
		damaged, done bool
	}{
		{name: "new version", version: number, file: good, done: true},
		{name: "damaged", version: number, file: good, damaged: true},
		{name: "another version inside", version: "9.9.8", file: good},
		{name: "does not start", version: number, file: pack(t, []byte("nothing"))},
	} {
		t.Run(c.name, func(t *testing.T) {
			sum := sha256.Sum256(c.file)
			if c.damaged {
				sum[0]++
			}
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/file" {
					w.Write(c.file)
					return
				}
				fmt.Fprintf(w, `{"tag_name":"v%s","assets":[{"name":"other"},{"name":%q,"browser_download_url":"%s/file","digest":"sha256:%s","size":%d}]}`,
					c.version, asset(c.version), srv.URL, hex.EncodeToString(sum[:]), len(c.file))
			}))
			defer srv.Close()

			folder := t.TempDir()
			at := filepath.Join(folder, "Tequila.exe")
			if runtime.GOOS == "darwin" {
				at = filepath.Join(folder, "Tequila.app", "Contents", "MacOS", name)
			}
			if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(at, program, 0o755); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(at)
			if err != nil {
				t.Fatal(err)
			}
			os.SameFile(before, before) // Windows only looks for what it compares now
			cmd := exec.Command(at)
			cmd.Env = append(os.Environ(), "UPDATE_FROM="+srv.URL)
			out, err := cmd.CombinedOutput()
			if err != nil || strings.Contains(string(out), "result: true <nil>") != c.done || !strings.Contains(string(out), "result: true") {
				t.Fatalf("%v: %s", err, out)
			}
			after, err := os.Stat(at)
			if err != nil {
				t.Fatal("the program is gone:", err)
			}
			if os.SameFile(before, after) == c.done {
				t.Errorf("replaced: %v", !c.done)
			}
			if out, err := exec.Command(at, "--version").Output(); err != nil || strings.TrimSpace(string(out)) != number {
				t.Errorf("does not start: %v %s", err, out)
			}
			if left, _ := os.ReadDir(folder); len(left) != 1 && runtime.GOOS != "windows" {
				t.Errorf("leaves %v", left)
			}
		})
	}
}

func TestTarget(t *testing.T) {
	for p, want := range map[string]string{
		"/usr/bin/tequila-launcher":                                 "",
		"/usr/local/bin/tequila-launcher":                           "/usr/local/bin/tequila-launcher",
		"/home/me/.local/bin/tequila-launcher":                      "/home/me/.local/bin/tequila-launcher",
		"/Applications/Tequila.app/Contents/MacOS/tequila-launcher": "/Applications/Tequila.app",
	} {
		if mac := strings.Contains(p, ".app"); mac != (runtime.GOOS == "darwin") || runtime.GOOS == "windows" {
			continue
		}
		if got := target(p); got != want {
			t.Errorf("%s: %q", p, got)
		}
	}
}
