package core

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestInstanceLifecycle(t *testing.T) {
	d := Dir(t.TempDir())
	if list, err := d.ListInstances(); err != nil || len(list) != 0 {
		t.Fatalf("empty data folder: %v, %v", list, err)
	}
	spec := Instance{Name: " Sky Pack! ", GameVersion: "1.21.1", Loader: Fabric, MemoryMB: 4096}
	a, err := d.CreateInstance(spec)
	if err != nil {
		t.Fatal(err)
	}
	b, err := d.CreateInstance(spec)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "sky-pack" || b.ID != "sky-pack-2" || a.Name != "Sky Pack!" {
		t.Fatalf("got %+v and %+v", a, b)
	}

	// Isolation: a file in one instance is not in the other.
	save := filepath.Join(d.GameDir(a.ID), "saves", "world")
	if err := os.WriteFile(save, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d.GameDir(b.ID), "saves", "world")); !os.IsNotExist(err) {
		t.Fatal("instances share files")
	}

	for _, name := range []string{"a.jar", "b.JAR", "c.jar.disabled"} {
		if err := os.WriteFile(filepath.Join(d.GameDir(a.ID), "mods", name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(d.GameDir(a.ID), "saves", "New World"), 0o755); err != nil {
		t.Fatal(err)
	}
	if mods, worlds := d.Contents(a.ID); mods != 2 || worlds != 1 {
		t.Fatalf("counted %d mods and %d worlds", mods, worlds)
	}

	// A copy takes the files along. Editing it leaves the original alone.
	c, err := d.CopyInstance(t.Context(), a)
	if err != nil || c.ID != "sky-pack-copy" {
		t.Fatalf("copied to %+v, %v", c, err)
	}
	if mods, worlds := d.Contents(c.ID); mods != 2 || worlds != 1 {
		t.Fatalf("the copy has %d mods and %d worlds", mods, worlds)
	}
	c.Name, c.Group = "Zoo", " Modded "
	if err := d.SaveInstance(c); err != nil {
		t.Fatal(err)
	}
	c.Name = " "
	if d.SaveInstance(c) == nil {
		t.Fatal("saved an instance without a name")
	}
	if d.SaveInstance(Instance{ID: "missing", Name: "x", GameVersion: "1", Loader: Fabric, MemoryMB: 4096}) == nil {
		t.Fatal("saved an instance that does not exist")
	}
	if list, _ := d.ListInstances(); len(list) != 3 || list[0] != a || list[2].Name != "Zoo" || list[2].Group != "Modded" {
		t.Fatalf("got %+v", list)
	}
	if _, err := d.DeleteInstance(c.ID); err != nil {
		t.Fatal(err)
	}

	// A damaged instance is reported but does not hide the rest.
	if err := os.MkdirAll(d.InstanceDir("broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	list, err := d.ListInstances()
	if err == nil || len(list) != 2 || list[0] != a {
		t.Fatalf("got %+v, %v", list, err)
	}

	// Deleting keeps the files.
	dst, err := d.DeleteInstance(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "minecraft", "saves", "world")); err != nil {
		t.Fatal(err)
	}
	if list, _ := d.ListInstances(); len(list) != 1 {
		t.Fatalf("got %+v", list)
	}
}

func TestRejectsPaths(t *testing.T) {
	d := Dir(t.TempDir())
	if err := os.MkdirAll(d.Instances(), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", ".", "..", "../instances", "a/b", "/"} {
		if _, err := d.DeleteInstance(id); err == nil {
			t.Errorf("DeleteInstance(%q) succeeded", id)
		}
		in := Instance{ID: id, Name: "x", GameVersion: "1", Loader: Fabric, MemoryMB: 4096}
		if _, err := d.CopyInstance(t.Context(), in); err == nil {
			t.Errorf("CopyInstance(t.Context(), %q) succeeded", id)
		}
		if d.SaveInstance(in) == nil {
			t.Errorf("SaveInstance(%q) succeeded", id)
		}
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"All the Mods 10": "all-the-mods-10",
		"../../etc":       "etc",
		"日本語":             "instance",
		"NUL":             "nul-instance",
		"com1":            "com1-instance",
	} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSettings(t *testing.T) {
	d := Dir(t.TempDir())
	s, err := d.LoadSettings()
	if err != nil || s.MemoryMB != defaultMemory() {
		t.Fatalf("defaults: %+v, %v", s, err)
	}
	s.Selected, s.MemoryMB = "sky-pack", 1
	if err := d.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if s, err = d.LoadSettings(); err != nil || s.Selected != "sky-pack" || s.MemoryMB != MinMemory {
		t.Fatalf("got %+v, %v", s, err)
	}
	if err := os.WriteFile(d.settings(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err = d.LoadSettings(); err == nil || s.MemoryMB != defaultMemory() {
		t.Fatalf("damaged file: %+v, %v", s, err)
	}
	if err := d.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(string(d), damagedName)); string(data) != "{" {
		t.Errorf("the damaged file was not kept: %q", data)
	}
}

func TestShotsAndSkins(t *testing.T) {
	d := Dir(t.TempDir())
	in, err := d.CreateInstance(Instance{Name: "A", GameVersion: "1", Loader: Vanilla, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Shots(in.ID); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	dir := filepath.Join(d.GameDir(in.ID), "screenshots")
	now := time.Now()
	for name, age := range map[string]time.Duration{"old.png": time.Hour, "new.png": 0, "notes.txt": 0} {
		path := filepath.Join(dir, name)
		if err := WriteFile(path, nil); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now, now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	got := d.Shots(in.ID)
	if len(got) != 2 || filepath.Base(got[0].Path) != "new.png" {
		t.Fatalf("got %+v", got)
	}
	if err := d.TrashFile(got[0].Path); err != nil || len(d.Shots(in.ID)) != 1 {
		t.Fatalf("not moved: %v", err)
	}

	// The same skin again is not saved twice.
	for _, add := range [][2]string{{"x", "my-skin.png"}, {"y", "my-skin-2.png"}, {"x", "my-skin.png"}} {
		want := add[1]
		if name, err := d.AddSkin("My skin", []byte(add[0])); err != nil || name != want {
			t.Fatalf("got %q, %v", name, err)
		}
	}
	if list, err := d.ListSkins(); err != nil || len(list) != 2 {
		t.Fatalf("got %v, %v", list, err)
	}

	outside := filepath.Join(t.TempDir(), "x.png")
	if err := os.WriteFile(outside, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outside, string(d) + "/../x.png", string(d), d.Instances()} {
		if d.TrashFile(path) == nil {
			t.Errorf("TrashFile(%q) succeeded", path)
		}
	}
}

func TestKeepAndRecent(t *testing.T) {
	d := Dir(t.TempDir())
	a, err := Keep(d.Pictures(), ".gif", []byte("one"))
	b, err2 := Keep(d.Pictures(), ".gif", []byte("one"))
	if err != nil || err2 != nil || a != b {
		t.Fatalf("kept as %q and %q, %v %v", a, b, err, err2)
	}
	if n := Size(d.Pictures()); n != 3 {
		t.Errorf("size is %d", n)
	}
	var s Settings
	for i := range 20 {
		s.UseSkin(string(rune('a' + i)))
	}
	s.UseSkin("r")
	if s.Skin != "r" || len(s.RecentSkins) != maxRecent || s.RecentSkins[0] != "r" || s.RecentSkins[1] != "t" || s.RecentSkins[3] != "q" {
		t.Errorf("recent skins are %v", s.RecentSkins)
	}
}

func TestMemory(t *testing.T) {
	mb := ComputerMB()
	if runtime.GOOS == "linux" && mb < 512 || mb%1024 != 0 {
		t.Errorf("the computer has %d MB", mb)
	}
	if n := MemoryLimit(); n < MinMemory || n > MaxMemory {
		t.Errorf("the limit is %d MB", n)
	}
}

func TestLeftovers(t *testing.T) {
	d := Dir(t.TempDir())
	for _, name := range []string{".new-1/minecraft/mods", ".new-pack-2", "real"} {
		if err := os.MkdirAll(filepath.Join(d.Instances(), name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d.Leftovers()
	if left, _ := os.ReadDir(d.Instances()); len(left) != 1 || left[0].Name() != "real" {
		t.Errorf("left %v", left)
	}
}

func TestRoom(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "not", "there")
	if err := Room(folder, 1); err != nil {
		t.Error(err)
	}
	if err := Room(folder, 1<<60); err == nil || !strings.Contains(err.Error(), "too full") {
		t.Errorf("got %v", err)
	}
}

// TestLock starts this test once more as the second copy of the launcher.
func TestLock(t *testing.T) {
	if dir := os.Getenv("TEQUILA_TEST_LOCK"); dir != "" {
		fmt.Printf("got it: %v\n", Dir(dir).Lock())
		return
	}
	// Not one of the test's own, as Windows cannot remove it before the end.
	folder, err := os.MkdirTemp("", "tequila-lock-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	d := Dir(folder)
	second := func() string {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLock$")
		cmd.Env = append(os.Environ(), "TEQUILA_TEST_LOCK="+string(d))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return string(out)
	}
	for range 2 { // a copy that has ended does not count
		if out := second(); !strings.Contains(out, "got it: true") {
			t.Fatalf("alone, but %s", out)
		}
	}
	if !d.Lock() {
		t.Fatal("cannot lock")
	}
	if out := second(); !strings.Contains(out, "got it: false") {
		t.Errorf("two copies at once: %s", out)
	}
}

func TestCopyLinks(t *testing.T) {
	d := Dir(t.TempDir())
	in, err := d.CreateInstance(Instance{Name: "A", GameVersion: "1.21", Loader: Vanilla, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	world := filepath.Join(t.TempDir(), "world")
	if err := WriteFile(filepath.Join(world, "level.dat"), []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(world, filepath.Join(d.GameDir(in.ID), "saves", "World")); err != nil {
		t.Skip("no links here: ", err)
	}
	twin, err := d.CopyInstance(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(d.GameDir(twin.ID), "saves", "World", "level.dat")
	if data, err := os.ReadFile(copied); err != nil || string(data) != "old" {
		t.Fatalf("the copy has %q, %v", data, err)
	}
	if err := os.WriteFile(copied, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(world, "level.dat")); string(data) != "old" {
		t.Error("the copy still has the world of the original")
	}
}

func TestPortable(t *testing.T) {
	root := t.TempDir()
	for _, program := range []string{"tequila-launcher", "Tequila.app/Contents/MacOS/tequila-launcher"} {
		at := filepath.Join(root, filepath.FromSlash(program))
		if d := portable(at); d != "" {
			t.Errorf("%s without a folder beside it uses %s", program, d)
		}
	}
	data := filepath.Join(root, portableName)
	if err := os.WriteFile(data, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if d := portable(filepath.Join(root, "tequila-launcher")); d != "" {
		t.Errorf("took a file for the folder: %s", d)
	}
	if err := errors.Join(os.Remove(data), os.Mkdir(data, 0o755)); err != nil {
		t.Fatal(err)
	}
	for _, program := range []string{"tequila-launcher", "Tequila.app/Contents/MacOS/tequila-launcher"} {
		if d := portable(filepath.Join(root, filepath.FromSlash(program))); d != Dir(data) {
			t.Errorf("%s uses %q", program, d)
		}
	}
}
