package launch

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/mojang"
)

// TestMain also stands in for Java, so that no test needs the real one.
func TestMain(m *testing.M) {
	switch os.Getenv("TEQUILA_TEST_JAVA") {
	case "":
		os.Exit(m.Run())
	case "broken":
		fmt.Println("no memory")
		os.Exit(1)
	}
	if slices.Contains(os.Args, "-version") {
		fmt.Fprintln(os.Stderr, `openjdk version "17.0.9" 2023-10-17`)
		os.Exit(0)
	}
	fmt.Println("command:", strings.Join(os.Args[1:], " "))
	in, _ := io.ReadAll(os.Stdin)
	for line := range strings.Lines(string(in)) {
		fmt.Println("word:", line)
	}
	if slices.Contains(os.Args, "-Dstay") {
		time.Sleep(time.Minute)
	}
	os.Exit(0)
}

// shop is a server that has files and counts what is asked for.
type shop struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string]string
	asked map[string]int
}

func newShop(t *testing.T) *shop {
	s := &shop{files: map[string]string{}, asked: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.asked[r.URL.Path]++
		text, ok := s.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, text)
	}))
	t.Cleanup(s.Close)
	return s
}

func sum(text string) string {
	h := sha1.Sum([]byte(text))
	return hex.EncodeToString(h[:])
}

// add puts a file into the shop and returns its description.
func (s *shop) add(name, text string) remote {
	s.files[name] = text
	return remote{URL: s.URL + name, SHA1: sum(text), Size: int64(len(text))}
}

func (s *shop) count() (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.asked {
		n += c
	}
	return n
}

// seeded returns a data folder that knows a small version of the game.
func seeded(t *testing.T, s *shop) (core.Dir, core.Instance) {
	t.Helper()
	d := core.Dir(t.TempDir())
	v := version{ID: "1.21", Type: "release", MainClass: "game.Main"}
	v.Downloads.Client = s.add("/client.jar", "the game")
	v.AssetIndex.ID, v.AssetIndex.remote = "17", s.add("/17.json", `{"objects":{}}`)
	v.Java.Component, v.Java.Major = "java-test", 17
	v.Libraries = []library{
		{Name: "a:known:1", Downloads: &downloads{Artifact: ptr(s.add("/known.jar", "a library"))}},
		{Name: "a:beside:1", URL: s.URL + "/maven"},
		{Name: "a:unknown:1", URL: s.URL + "/maven"},
	}
	v.Libraries[0].Downloads.Artifact.Path = "a/known/1/known-1.jar"
	s.add("/maven/a/beside/1/beside-1.jar", "with its hash beside it")
	s.add("/maven/a/beside/1/beside-1.jar.sha1", sum("with its hash beside it")+"  beside-1.jar\n")
	s.add("/maven/a/unknown/1/unknown-1.jar", "without a hash")
	v.Arguments.JVM = []argument{{Value: []string{"-cp", "${classpath}"}}}
	v.Arguments.Game = []argument{{Value: []string{"--accessToken", "${auth_access_token}"}}}

	text, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	described := s.add("/1.21.json", string(text))
	s.add("/manifest", asJSON(t, mojang.Manifest{Versions: []mojang.Version{{ID: "1.21", URL: described.URL, SHA1: described.SHA1}}}))
	old := mojang.ManifestURL
	mojang.ManifestURL = s.URL + "/manifest"
	t.Cleanup(func() { mojang.ManifestURL = old })
	if err := core.WriteFile(filepath.Join(versions(d), "1.21", "1.21.json"), text); err != nil {
		t.Fatal(err)
	}
	var r runtimeFiles
	program := s.add("/java", "not a real one")
	list := `{"files":{"` + filepath.ToSlash(strings.TrimPrefix(javaProgram("x"), "x"+string(filepath.Separator))) + `":{"type":"file","executable":true,"downloads":{"raw":` + asJSON(t, program) + `}}}}`
	if err := json.Unmarshal([]byte(list), &r); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFile(filepath.Join(javas(d), "java-test.json"), []byte(list)); err != nil {
		t.Fatal(err)
	}
	in, err := d.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21", Loader: core.Vanilla, MemoryMB: 1024})
	if err != nil {
		t.Fatal(err)
	}
	return d, in
}

func ptr[T any](v T) *T { return &v }

func asJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPrepare(t *testing.T) {
	s := newShop(t)
	d, in := seeded(t, s)
	g, err := Prepare(t.Context(), d, in, &Progress{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{g.client: "the game", g.java: "not a real one"}
	for i, text := range []string{"a library", "with its hash beside it", "without a hash"} {
		want[g.classpath[i]] = text
	}
	whole := func(when string) {
		t.Helper()
		for path, text := range want {
			if data, err := os.ReadFile(path); err != nil || string(data) != text {
				t.Errorf("%s: %s has %q, %v", when, filepath.Base(path), data, err)
			}
		}
	}
	whole("at first")

	n := s.count()
	if _, err := Prepare(t.Context(), d, in, &Progress{}); err != nil || s.count() != n {
		t.Errorf("the second start asks for %d files, %v", s.count()-n, err)
	}

	// Another instance is being downloaded, which only matters to one that needs
	// something too.
	one <- struct{}{}
	if _, err := Prepare(t.Context(), d, in, &Progress{}); err != nil {
		t.Errorf("did not start during another download: %v", err)
	}
	os.Remove(g.classpath[0])
	soon, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	if _, err := Prepare(soon, d, in, &Progress{}); !errors.Is(err, context.DeadlineExceeded) || s.count() != n {
		t.Errorf("did not wait: %v", err)
	}
	cancel()
	<-one
	if _, err := Prepare(t.Context(), d, in, &Progress{}); err != nil {
		t.Error(err)
	}

	// Damage that leaves the size as it is.
	for path, text := range want {
		if text == "without a hash" {
			continue
		}
		if err := os.WriteFile(path, []byte(strings.Repeat("x", len(text))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mine := filepath.Join(d.GameDir(in.ID), "options.txt")
	if err := os.WriteFile(mine, []byte("fov:1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Repair(t.Context(), d, in, &Progress{}); err != nil {
		t.Fatal(err)
	}
	whole("after the repair")
	if data, _ := os.ReadFile(mine); string(data) != "fov:1" {
		t.Error("the player's options are gone")
	}

	// A server that sends something else than it promises.
	os.Remove(g.classpath[1])
	s.mu.Lock()
	s.files["/maven/a/beside/1/beside-1.jar"] = "something else"
	s.mu.Unlock()
	if err := fetch(t.Context(), &Progress{}, "", []file{{path: g.classpath[1], url: s.URL + "/maven/a/beside/1/beside-1.jar"}}); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("took a file with a wrong hash: %v", err)
	}
	if _, err := os.Stat(g.classpath[1]); err == nil {
		t.Error("the wrong file is in place")
	}
}

func TestCleanUp(t *testing.T) {
	s := newShop(t)
	d, in := seeded(t, s)
	half := []string{filepath.Join(assets(d), "objects", "ab", ".part-1"), filepath.Join(versions(d), ".part-install-2", "installer.jar"), filepath.Join(libraries(d), ".tmp-3")}
	for _, path := range append(half, unfinished(d)) {
		if err := core.WriteFile(path, nil); err != nil {
			t.Fatal(err)
		}
	}
	CleanUp(d)
	for _, path := range half {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s is still there", path)
		}
	}
	if _, err := os.Stat(filepath.Join(versions(d), "1.21", "1.21.json")); err != nil {
		t.Error(err)
	}
	if _, err := Prepare(t.Context(), d, in, &Progress{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(unfinished(d)); err == nil {
		t.Error("the mark is still there")
	}
}

func TestStart(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEQUILA_TEST_JAVA", "yes")
	s := newShop(t)
	d, in := seeded(t, s)
	in.Java, in.JavaOptions = self, "-Dmine=1"
	g, err := Prepare(t.Context(), d, in, &Progress{})
	if err != nil {
		t.Fatal(err)
	}
	if s.asked["/java"] != 0 {
		t.Error("got Mojang's Java too")
	}
	r, err := g.Start(Player{Name: "Beans", Token: "a-long-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(); err != nil || r.Running() {
		t.Fatal(err)
	}
	lines, _ := r.Log()
	log := strings.Join(lines, "\n")
	command, rest, _ := strings.Cut(log, "\n")
	if !strings.HasSuffix(command, "-Dmine=1 tequila.Starter") || strings.Contains(command, "accessToken") || !strings.Contains(command, "starter.jar") {
		t.Errorf("Java was started with %s", command)
	}
	if rest != "word: game.Main\nword: --accessToken\nword: (hidden)" {
		t.Errorf("the game got %q", rest)
	}

	g.instance.JavaOptions = "-Dstay"
	if r, err = g.Start(Player{}); err != nil {
		t.Fatal(err)
	}
	if !r.Running() {
		t.Error("not running")
	}
	// A launcher that is opened later finds the game, and does not start another.
	again, _ := Running(d, in.ID)
	if again == nil || !again.Running() {
		t.Fatal("did not find the game that is running")
	}
	if off := again.Since.Sub(r.Since).Abs(); off > 5*time.Second {
		t.Errorf("found another start, %v off", off)
	}
	if _, err := g.Start(Player{}); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Errorf("started twice: %v", err)
	}
	if err := again.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := again.Wait(); err != nil || again.Running() {
		t.Errorf("the game that was found: %v", err)
	}
	_ = r.Wait() // it was not asked to stop by this one
	if r, missed := Running(d, in.ID); r != nil || missed != 0 {
		t.Error("found a game that has ended")
	}

	if r, err = g.Start(Player{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(); err != nil {
		t.Errorf("being stopped counts as a crash: %v", err)
	}
}

func TestOwnJava(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEQUILA_TEST_JAVA", "yes")
	if got, err := ownJava(t.Context(), self, "1.21", 17); err != nil || got != self {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := ownJava(t.Context(), self, "26.4.1", 25); err == nil || !strings.Contains(err.Error(), "needs Java 25 or newer, and the one you chose is Java 17") {
		t.Errorf("got %v", err)
	}
	t.Setenv("TEQUILA_TEST_JAVA", "broken")
	if _, err := ownJava(t.Context(), self, "1.21", 17); err == nil {
		t.Error("took a Java that does not start")
	}

	home := t.TempDir()
	if _, err := FindJava(home); err == nil {
		t.Error("found Java in an empty folder")
	}
	if _, err := FindJava("java"); err == nil {
		t.Error("took a path that depends on the folder")
	}
	program := filepath.Join(home, "bin", filepath.Base(javaProgram("")))
	if err := core.WriteFile(program, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := FindJava(` "` + home + `" `); err != nil || got != program {
		t.Errorf("got %q, %v", got, err)
	}
	for out, want := range map[string]int{`java version "1.8.0_514"`: 8, `openjdk version "21.0.1" 2023-10-17`: 21, `openjdk version "25" 2025`: 25, "hello": 0} {
		if got := javaNumber(out); got != want {
			t.Errorf("%s: got %d", out, got)
		}
	}
}

func TestWords(t *testing.T) {
	for in, want := range map[string][]string{
		"":               nil,
		"  -a   -b=1 ":   {"-a", "-b=1"},
		`-p="a b" 'c d'`: {"-p=a b", "c d"},
		`"" -x`:          {"", "-x"},
		`-d=C:\new "un`:  {`-d=C:\new`, "un"},
	} {
		if got := words(in); !slices.Equal(got, want) {
			t.Errorf("%s: got %q", in, got)
		}
	}
}

func TestMissed(t *testing.T) {
	d := core.Dir(t.TempDir())
	start := time.Now().Add(-5 * time.Hour).Truncate(time.Second)
	for name, c := range map[string]struct {
		log  time.Duration // after the start
		want time.Duration
	}{
		"played": {90 * time.Minute, 90 * time.Minute},
		"before": {-time.Hour, 0}, // the log is of another day
	} {
		log := filepath.Join(d.GameDir(name), "logs", "latest.log")
		for path, at := range map[string]time.Time{runningFile(d, name): start, log: start.Add(c.log)} {
			if err := core.WriteFile(path, []byte("1")); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}
		if r, missed := Running(d, name); r != nil || missed != c.want {
			t.Errorf("%s: %v, missed %v", name, r, missed)
		}
		// It counts once.
		if _, missed := Running(d, name); missed != 0 {
			t.Errorf("%s: missed %v again", name, missed)
		}
	}
}
