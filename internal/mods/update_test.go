package mods

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
)

// packOf makes a version of a pack. Mods are given as project, file and
// contents, and the other files as path and contents.
func (s *packSite) packOf(id, game string, mods [][3]string, others ...string) content.Version {
	var files []string
	for _, m := range mods {
		s.files["/"+m[1]] = []byte(m[2])
		files = append(files, fmt.Sprintf(`{"path":%q,"hashes":{"sha1":%q},"downloads":[%q],"fileSize":%d}`, "mods/"+m[1], hashOf(m[2]), s.url+"/"+m[1], len(m[2])))
		if m[0] != "" {
			s.found[hashOf(m[2])] = content.Found{Kind: content.Mod, Project: content.Project{ID: m[0], Title: strings.ToUpper(m[0])}, Version: content.Version{ID: m[1], Name: m[1]}}
		}
	}
	parts := []string{"modrinth.index.json", `{"formatVersion":1,"game":"minecraft","files":[` + strings.Join(files, ",") + `],"dependencies":{"minecraft":"` + game + `","fabric-loader":"0.18.5"}}`}
	for i := 0; i < len(others); i += 2 {
		parts = append(parts, "overrides/"+others[i], others[i+1])
	}
	v := s.archive(parts...)
	v.ID, v.Name = id, "Pack "+id
	return v
}

// change writes, or with nil removes, files in the game folder.
func change(t *testing.T, d core.Dir, id string, files map[string]*string) {
	t.Helper()
	for name, body := range files {
		at := filepath.Join(d.GameDir(id), filepath.FromSlash(name))
		err := os.MkdirAll(filepath.Dir(at), 0o755)
		if body == nil {
			err = errors.Join(err, os.Remove(at))
		} else {
			err = errors.Join(err, os.WriteFile(at, []byte(*body), 0o644))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestUpdatePack(t *testing.T) {
	d, s := core.Dir(t.TempDir()), newPackSite(t)
	mod := func(p, f, b string) [3]string { return [3]string{p, f, b} }
	v1 := s.packOf("v1", "1.21.1", [][3]string{
		mod("a", "a-1.jar", "a1"), mod("same", "same.jar", "same"), mod("off", "off-1.jar", "off1"), mod("gone", "gone-1.jar", "gone1"),
		mod("own", "own-1.jar", "own1"), mod("lib", "lib.jar", "lib"), mod("dropped", "dropped.jar", "dropped"), mod("", "plain.jar", "plain1"), mod("", "Case.jar", "case1"), mod("", "CaseOff.jar", "caseoff1"),
	}, "config/untouched.txt", "1", "config/edited.txt", "1", "config/editedsame.txt", "1", "config/removed.txt", "1", "config/old.txt", "1", "config/oldedited.txt", "1", "config/deleted.txt", "1")
	in, _, err := InstallPack(t.Context(), d, s, content.Project{ID: "P", Title: "Pack"}, v1, 2048, &Job{})
	if err != nil {
		t.Fatal(err)
	}

	// What the player does.
	list, err := List(d, in.ID)
	if err != nil {
		t.Fatal(err)
	}
	item := func(name string) Item {
		return list[slices.IndexFunc(list, func(i Item) bool { return i.File == name })]
	}
	if err := errors.Join(Turn(d, in.ID, item("off-1.jar"), false), Turn(d, in.ID, item("plain.jar"), false), Turn(d, in.ID, item("CaseOff.jar"), false), Remove(d, in.ID, item("gone-1.jar")), Remove(d, in.ID, item("own-1.jar"))); err != nil {
		t.Fatal(err)
	}
	mine := "mine"
	change(t, d, in.ID, map[string]*string{"config/edited.txt": &mine, "config/editedsame.txt": &mine, "config/oldedited.txt": &mine, "config/deleted.txt": nil,
		"mods/own-9.jar": &mine, "mods/user.jar": &mine, "saves/World/level.dat": &mine, "config/new.txt": &mine})
	list, _ = List(d, in.ID)
	for i := range list {
		switch list[i].File {
		case "own-9.jar":
			list[i].Site, list[i].Project, list[i].Title = "Test", "own", "OWN"
		case "user.jar":
			list[i].Site, list[i].Project, list[i].Needs = "Test", "user", []string{"lib"}
		}
	}
	if err := save(d, in.ID, list); err != nil {
		t.Fatal(err)
	}
	in.Name, in.MemoryMB = "Renamed", 4096
	if err := d.SaveInstance(in); err != nil {
		t.Fatal(err)
	}

	v2 := s.packOf("v2", "1.21.4", [][3]string{
		mod("a", "a-2.jar", "a2"), mod("same", "same.jar", "same"), mod("off", "off-2.jar", "off2"), mod("gone", "gone-2.jar", "gone2"),
		mod("own", "own-2.jar", "own2"), mod("fresh", "fresh.jar", "fresh"), mod("", "plain.jar", "plain2"), mod("", "case.jar", "case2"), mod("", "caseoff.jar", "caseoff2"),
	}, "config/untouched.txt", "2", "config/edited.txt", "2", "config/editedsame.txt", "1", "config/removed.txt", "1", "config/deleted.txt", "2", "config/new.txt", "2")

	before := tree(t, d, in.ID)
	record, _ := os.ReadFile(d.PackFile(in.ID))
	untouched := func(what string) {
		t.Helper()
		same(t, tree(t, d, in.ID), before)
		if now, _ := os.ReadFile(d.PackFile(in.ID)); string(now) != string(record) {
			t.Errorf("%s: the record changed", what)
		}
		if _, err := os.Lstat(filepath.Join(d.InstanceDir(in.ID), stageName)); err == nil {
			t.Errorf("%s: something is left", what)
		}
	}
	// A download that fails, and a player who cancels, change nothing.
	file := s.files["/fresh.jar"]
	delete(s.files, "/fresh.jar")
	if _, err := UpdatePack(t.Context(), d, s, in.ID, v2, &Job{}); err == nil {
		t.Fatal("a missing file is no problem")
	}
	untouched("missing file")
	s.files["/fresh.jar"] = file
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := UpdatePack(ctx, d, s, in.ID, v2, &Job{}); err == nil {
		t.Fatal("cancelled, but updated")
	}
	untouched("cancelled")

	var j Job
	report, err := UpdatePack(t.Context(), d, s, in.ID, v2, &j)
	if err != nil {
		t.Fatal(err)
	}
	same(t, tree(t, d, in.ID), map[string]string{
		"mods/a-2.jar": "a2", "mods/same.jar": "same", "mods/off-2.jar.disabled": "off2", "mods/own-9.jar": mine, "mods/user.jar": mine,
		"mods/lib.jar": "lib", "mods/fresh.jar": "fresh", "mods/plain.jar.disabled": "plain2", "mods/case.jar": "case2", "mods/caseoff.jar.disabled": "caseoff2",
		"config/untouched.txt": "2", "config/edited.txt": mine, "config/edited.txt.pack-new": "2", "config/editedsame.txt": mine, "config/removed.txt": "1",
		"config/oldedited.txt": mine, "config/new.txt": mine, "config/new.txt.pack-new": "2", "saves/World/level.dat": mine,
	})
	if j.total.Load() != int64(len("a2off2freshplain2case2caseoff2")) || j.Part() != 1 {
		t.Errorf("downloaded %d bytes, more than needed", j.total.Load())
	}
	if want := []string{"config/edited.txt", "config/new.txt"}; !slices.Equal(report.Beside, want) {
		t.Errorf("beside: %v", report.Beside)
	}
	if want := []string{"config/deleted.txt", "mods/gone-2.jar", "mods/own-2.jar", "config/oldedited.txt", "mods/lib.jar"}; !slices.Equal(report.Kept, want) {
		t.Errorf("kept: %v", report.Kept)
	}
	all, err := d.ListInstances()
	if err != nil || len(all) != 1 || all[0].Name != "Renamed" || all[0].GameVersion != "1.21.4" || all[0].MemoryMB != 4096 {
		t.Errorf("instance %+v, %v", all, err)
	}
	marks := map[string]bool{}
	list, _ = List(d, in.ID)
	for _, i := range list {
		marks[i.File+" "+i.Title] = i.Pack
	}
	got, _ := json.Marshal(marks)
	if string(got) != `{"a-2.jar A":true,"case.jar ":true,"caseoff.jar ":true,"fresh.jar FRESH":true,"lib.jar LIB":false,"off-2.jar OFF":true,"own-9.jar OWN":false,"plain.jar ":true,"same.jar SAME":true,"user.jar ":false}` {
		t.Errorf("items %s", got)
	}
	if p := PackOf(d, in.ID); p == nil || p.Version.ID != "v2" || p.Project.ID != "P" {
		t.Errorf("pack %+v", p)
	}
	// Once more changes nothing.
	before = tree(t, d, in.ID)
	delete(before, "x")
	if r, err := UpdatePack(t.Context(), d, s, in.ID, v2, &Job{}); err != nil || len(r.Beside)+len(r.Kept) > 0 {
		t.Errorf("again: %+v, %v", r, err)
	}
	same(t, tree(t, d, in.ID), before)
}

// TestInterrupted stops an update after every single step, as a power cut would.
func TestInterrupted(t *testing.T) {
	moves := []move{{To: "minecraft/drop"}, {From: "files/a", To: "minecraft/a"}, {From: "files/b", To: "minecraft/new/b"}, {From: "pack.json", To: "pack.json"}}
	for most, steps := [2]int{}, 0; steps <= most[0]; steps++ {
		for undone := 0; undone <= most[1]; undone++ { // and the way back may be interrupted as well
			d := core.Dir(t.TempDir())
			dir := d.InstanceDir("x")
			stage := filepath.Join(dir, stageName)
			write := func(name, body string) {
				if err := core.WriteFile(filepath.Join(dir, name), []byte(body)); err != nil {
					t.Fatal(err)
				}
			}
			write("minecraft/drop", "drop")
			write("minecraft/a", "old a")
			write("pack.json", "old")
			before := tree(t, d, "x")
			write(stageName+"/files/a", "new a")
			write(stageName+"/files/b", "new b")
			write(stageName+"/pack.json", "new")
			if err := errors.Join(os.MkdirAll(filepath.Join(stage, "old"), 0o755), core.WriteJSON(filepath.Join(stage, planName), moves)); err != nil {
				t.Fatal(err)
			}
			// To another disk, a file is copied first and then removed.
			copied := func(from, to string) (steps []func()) {
				return []func(){func() {
					if data, err := os.ReadFile(from); err == nil {
						if err := core.WriteFile(to, data); err != nil {
							t.Fatal(err)
						}
						write(filepath.Join(filepath.Dir(strings.TrimPrefix(to, dir)), ".new-1", "x"), "half")
					}
				}, func() { os.Remove(from) }}
			}
			var all, back []func()
			for i, m := range moves {
				to, from, next := filepath.Join(dir, m.To), filepath.Join(stage, m.From), oldFile(stage, i)+".new"
				all = append(all, copied(to, oldFile(stage, i))...)
				if m.From != "" {
					all = append(append(all, func() { os.Rename(from, next) }), copied(next, to)...)
				}
			}
			for i, m := range slices.Backward(moves) {
				to, from := filepath.Join(dir, m.To), filepath.Join(stage, m.From)
				back = append(back, func() {
					if m.From != "" && !fileThere(from) {
						os.Remove(to)
					}
				}, func() {
					if m.From != "" && !fileThere(from) {
						core.WriteFile(from, nil)
					}
				})
				back = append(back, copied(oldFile(stage, i), to)...)
			}
			if steps == 0 && undone == 0 {
				most = [2]int{len(all), len(back)}
			}
			for _, do := range all[:steps] {
				do()
			}
			for _, do := range back[:undone] {
				do()
			}
			if err := Recover(d); err != nil {
				t.Fatal(err)
			}
			same(t, tree(t, d, "x"), before)
			if data, _ := os.ReadFile(filepath.Join(dir, "pack.json")); string(data) != "old" {
				t.Errorf("after %d steps, %d back, the record is %q", steps, undone, data)
			}
			if _, err := os.Lstat(stage); err == nil {
				t.Errorf("after %d steps, %d back, something is left", steps, undone)
			}
		}
	}
	// A move that cannot be done undoes the others.
	d := core.Dir(t.TempDir())
	dir := d.InstanceDir("x")
	for name, body := range map[string]string{"minecraft/a": "old", "minecraft/block": "file", stageName + "/files/a": "new", stageName + "/files/b": "b"} {
		if err := core.WriteFile(filepath.Join(dir, name), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	before := tree(t, d, "x")
	if err := carryOut(dir, []move{{From: "files/a", To: "minecraft/a"}, {From: "files/b", To: "minecraft/block/b"}}); err == nil {
		t.Error("a file became a folder")
	}
	same(t, tree(t, d, "x"), before)
}

// TestUpdateLinked updates a modpack whose mods are on another disk.
func TestUpdateLinked(t *testing.T) {
	d, s := core.Dir(t.TempDir()), newPackSite(t)
	v1 := s.packOf("v1", "1.21.1", [][3]string{{"a", "a-1.jar", "a1"}, {"gone", "gone.jar", "gone"}, {"", "plain.jar", "p1"}})
	in, _, err := InstallPack(t.Context(), d, s, content.Project{ID: "P", Title: "Pack"}, v1, 2048, &Job{})
	if err != nil {
		t.Fatal(err)
	}
	elsewhere(t, d, in.ID, "mods")
	has := func(want map[string]string) {
		t.Helper()
		got := map[string]string{}
		for _, n := range names(t, d, in.ID) {
			data, _ := os.ReadFile(filepath.Join(d.GameDir(in.ID), "mods", n))
			got[n] = string(data)
		}
		same(t, got, want)
	}
	// One that fails is undone.
	stage := filepath.Join(d.InstanceDir(in.ID), stageName)
	if err := core.WriteFile(filepath.Join(stage, "files", "plain"), []byte("p2")); err != nil {
		t.Fatal(err)
	}
	if err := carryOut(d.InstanceDir(in.ID), []move{{To: "minecraft/mods/gone.jar"}, {From: "files/plain", To: "minecraft/mods/plain.jar"}, {From: "files/none", To: "minecraft/mods/none.jar"}}); err == nil {
		t.Error("moved a file that is not there")
	}
	has(map[string]string{"a-1.jar": "a1", "gone.jar": "gone", "plain.jar": "p1"})

	v2 := s.packOf("v2", "1.21.1", [][3]string{{"a", "a-2.jar", "a2"}, {"", "plain.jar", "p2"}})
	if _, err := UpdatePack(t.Context(), d, s, in.ID, v2, &Job{}); err != nil {
		t.Fatal(err)
	}
	has(map[string]string{"a-2.jar": "a2", "plain.jar": "p2"})
}

func TestBetter(t *testing.T) {
	v := func(id, channel, game string) content.Version {
		return content.Version{ID: id, Channel: channel, GameVersions: []string{game}}
	}
	list := []content.Version{v("7", "release", "1.22"), v("6", "alpha", "1.21"), v("5", "release", "1.21"), v("4", "beta", "1.21"), v("3", "release", "1.21")}
	for id, want := range map[string]string{"3": "5", "5": "", "4": "6", "6": "", "unknown": "5"} {
		got := ""
		if b := (PackInfo{Version: content.Version{ID: id}}).Better(list, "1.21"); b != nil {
			got = b.ID
		}
		if got != want {
			t.Errorf("from %s to %q, want %q", id, got, want)
		}
	}
}

func TestRecoverUnfinished(t *testing.T) {
	d := core.Dir(t.TempDir())
	dir := d.InstanceDir("x")
	for _, name := range []string{incomingName + "1/0", stageName + "/files/a", "minecraft/mods/a.jar"} {
		if err := core.WriteFile(filepath.Join(dir, name), nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := Recover(d); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 || left[0].Name() != "minecraft" {
		t.Errorf("left %v", left)
	}
}
