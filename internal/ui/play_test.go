package ui

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/semantic"

	"github.com/froyln/tequila-launcher/internal/auth"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/launch"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// fakeGame is a game that runs until it is told to end.
type fakeGame struct {
	once  sync.Once
	ended chan struct{}
	err   error
	lines []string
}

func newFakeGame() *fakeGame {
	return &fakeGame{ended: make(chan struct{}), lines: []string{
		"[21:04:11] [main/INFO]: Loading Minecraft 1.21.1 with Fabric Loader 0.20.1",
		"[21:04:13] [Render thread/WARN]: Missing sound for event: minecraft:item.goat_horn.play",
		"[21:04:15] [Render thread/ERROR]: Reported exception thrown!",
		"java.lang.IllegalStateException: The beans are gone",
		"    at net.minecraft.client.main.Main.main(Main.java:250)",
	}}
}

func (g *fakeGame) end(err error) {
	g.once.Do(func() { g.err = err; close(g.ended) })
}

func (g *fakeGame) Running() bool {
	select {
	case <-g.ended:
		return false
	default:
		return true
	}
}
func (g *fakeGame) Wait() error          { <-g.ended; return g.err }
func (g *fakeGame) Stop() error          { g.end(nil); return nil }
func (g *fakeGame) Kill() error          { g.end(nil); return nil }
func (g *fakeGame) Log() ([]string, int) { return g.lines, len(g.lines) }

// played returns the name of the instance that was started, and ends its game.
func (s *screen) played() string {
	for _, it := range s.app.library.items {
		if r := s.app.active(it.ID); r != nil {
			s.waitFor("the game", func() bool { return r.game != nil })
			r.game.Stop()
			s.waitFor("the end of the game", func() bool { return r.over })
			delete(s.app.runs, it.ID)
			return it.Name
		}
	}
	return ""
}

func TestPlay(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.settings.Account, a.settings.AccountID, a.settings.Accounts = "", "", nil
	defer func(old string) { auth.ClientID = old }(auth.ClientID)
	auth.ClientID = ""
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096}); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	it := a.library.items[0]
	out := os.Getenv("TEQUILA_SNAPSHOT")
	picture := func(name string) {
		if out != "" {
			s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
			s.save(out, name)
		}
	}

	proceed, problem, who := make(chan struct{}), error(nil), launch.Player{}
	var game *fakeGame
	a.startGame = func(ctx context.Context, _ core.Dir, _ core.Instance, p launch.Player, progress *launch.Progress) (process, string, error) {
		who = p
		progress.Begin("Downloading Minecraft", 200)
		progress.Add(90)
		select {
		case <-proceed:
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
		if problem != nil {
			return nil, "", problem
		}
		game = newFakeGame()
		return game, "0.20.1", nil
	}

	s.click("Beans")
	s.waitFor("the panel", func() bool { return s.has("Play Beans") })
	s.click("Play Beans")
	if len(a.runs) != 0 || !a.toast.bad {
		t.Fatal("does not say that signing in is not possible")
	}
	a.toast, auth.ClientID = toast{}, "test"
	s.click("Play Beans")
	if a.modal == nil {
		t.Fatal("nobody was asked to sign in")
	}
	picture("play-who")
	s.click("Not now")
	if a.modal != nil || len(a.runs) != 0 {
		t.Fatal("the game started anyway")
	}
	a.start(it)
	s.waitFor("the question to sign in", func() bool { return a.modal != nil && len(a.runs) == 0 })
	if who.Name != "" || who.Demo {
		t.Fatal("somebody without an account played")
	}
	s.click("Not now")
	a.settings.Account, a.settings.AccountID = "Player", "player"
	s.click("Play Beans")
	r := a.active(it.ID)
	s.waitFor("the download", func() bool { _, part := r.status(); return part > 0.4 })
	if text, _ := r.status(); text != "Downloading Minecraft, 45%" || who.Demo || who.UUID != "player" {
		t.Fatalf("shows %q for %+v", text, who)
	}
	s.press(key.NameReturn) // must not cancel
	picture("play-download")
	a.settings.Design, a.settings.Panel = "minimal", "hidden"
	s.frame()
	s.waitFor("the icon", func() bool { return a.worlds.loading == 0 })
	picture("play-download-minimal")
	if !s.has("Cancel Beans") {
		t.Error("the instance itself has no button to cancel")
	}
	a.settings.Design, a.settings.Panel = "worlds", "right"
	s.waitFor("the panel", func() bool { return a.slide.at == 100 })
	s.click("Cancel Beans")
	s.waitFor("the download to stop", func() bool { return a.active(it.ID) == nil })
	if a.toast.text != "" || s.has("Log") {
		t.Errorf("cancelling left %q or a log behind", a.toast.text)
	}

	problem = errors.New("the disk is full")
	close(proceed)
	s.click("Play Beans")
	s.waitFor("the error", func() bool { return a.toast.bad })
	if a.toast.text != "Could not start Beans. The disk is full" {
		t.Errorf("shows %q", a.toast.text)
	}
	a.toast, problem = toast{}, nil

	s.click("Play Beans")
	s.waitFor("the game", func() bool { return s.has("Stop Beans") })
	if saved, err := a.dir.ListInstances(); err != nil || saved[0].LoaderVersion != "0.20.1" || saved[0].Played.IsZero() {
		t.Errorf("saved %+v, %v", saved, err)
	}
	s.press(key.NameReturn) // must not stop
	s.press(key.NameDeleteForward)
	if a.modal != nil || a.active(it.ID) == nil {
		t.Fatal("the keys reached a game that is running")
	}
	a.toast = toast{}
	picture("play-running")
	s.frame()
	for _, n := range s.router.AppendSemantics(nil) {
		if n.Desc.Class == semantic.Button && n.Desc.Label == "Log" {
			t.Error("the log is twice in the panel")
		}
	}
	s.click("Log of Beans")
	picture("play-log")
	s.click("Copy")
	s.click("Close")
	if a.modal != nil || !strings.HasPrefix(a.toast.text, "Log copied") {
		t.Fatal("the log did not close or was not copied")
	}
	s.click("Stop Beans")
	if game.Running() == false {
		t.Fatal("stopped without a question")
	}
	a.runs[it.ID].since = time.Now().Add(-200 * time.Minute)
	s.click("Stop")
	s.waitFor("the game to close", func() bool { return a.active(it.ID) == nil })
	if saved, err := a.dir.ListInstances(); err != nil || saved[0].PlayedSeconds != 12000 || it.PlayedSeconds != 12000 {
		t.Errorf("counted %d, saved %+v, %v", it.PlayedSeconds, saved, err)
	}
	if !s.has("Played for 3 h 20 min, last today") {
		t.Error("does not tell how long it was played")
	}
	picture("play-time")
	if a.modal != nil {
		t.Fatal("stopping was taken for a crash")
	}

	s.click("Play Beans")
	s.waitFor("the game", func() bool { return s.has("Stop Beans") })
	game.end(errors.New("exit status 1"))
	s.waitFor("the log of the crash", func() bool { return a.modal != nil })
	picture("play-crash")
}

// TestLocked must not ask to sign in again when only the keychain is closed.
func TestLocked(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux can tell")
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent")
	if _, _, err := renew(t.Context(), "player"); !errors.Is(err, auth.ErrNoKeychain) {
		t.Errorf("with an account: %v", err)
	}
	if _, _, err := renew(t.Context(), ""); !errors.Is(err, auth.ErrExpired) {
		t.Errorf("without an account: %v", err)
	}
}

func TestAccount(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.settings.Account, a.settings.AccountID, a.settings.Accounts = "", "", nil
	defer func(old string) { auth.ClientID = old }(auth.ClientID)
	auth.ClientID = ""
	s.click("Settings")
	s.click("Account")
	if s.has("Sign in") {
		t.Fatal("offers a sign-in that cannot work")
	}
	auth.ClientID = "test"
	s.frame()
	if !s.has("Sign in") {
		t.Fatal("there is no way to sign in")
	}
	signedIn(a, "Beans", "0123")
	s.frame()
	if !s.has("Sign out") {
		t.Fatal("there is no way to sign out")
	}
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.save(out, "settings-account")
	}
}

func TestClose(t *testing.T) {
	s := newScreen(t, 1)
	a, quits := s.app, 0
	a.quit = func() { quits++ }
	if !a.mayClose() {
		t.Fatal("does not close though nothing is going on")
	}
	ctx, _ := a.begin("beans Modrinth sodium", "")
	if a.mayClose() {
		t.Fatal("closes during an installation")
	}
	s.click("Keep going")
	if a.modal != nil || quits != 0 || ctx.Err() != nil {
		t.Fatal("did not go on")
	}
	stopped := false
	a.runs = map[string]*run{"beans": {cancel: func() { stopped = true }}}
	a.jobs, a.modal = nil, nil
	if a.mayClose() {
		t.Fatal("closes while Minecraft is being downloaded")
	}
	a.modal = nil
	ctx, _ = a.begin("beans Modrinth sodium", "")
	a.mayClose()
	s.click("Close")
	if quits != 1 || !stopped || ctx.Err() == nil || !a.mayClose() {
		t.Fatal("did not close")
	}
}

func TestTuning(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096}); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s.click("Beans")
	s.click("Edit")
	s.click("Java and window")
	s.click("Path to your own Java")
	s.write("/nowhere/java")
	s.click("Save changes")
	if !a.toast.bad || a.page != pageForm {
		t.Fatal("took a Java that is not there")
	}
	a.toast = toast{}
	a.form.tuning.java.SetText(self)
	s.click("No options")
	s.write("-XX:+UseZGC")
	s.click("Own size")
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
		s.save(out, "tuning")
		size := s.size
		s.size = image.Pt(960, 620)
		s.frame()
		s.save(out, "tuning-small")
		a.settings.Design = "minimal"
		s.frame()
		s.save(out, "tuning-minimal")
		a.settings.Design, s.size = "worlds", size
		a.form.part.index = 0
		s.frame()
		s.save(out, "tuning-general")
		a.form.part.index = 1
	}
	s.click("Save changes")
	s.waitFor("the change", func() bool { return a.page == pageLibrary && a.library.items[0].Width == 1280 })
	if in := a.library.items[0].Instance; in.Java != self || in.JavaOptions != "-XX:+UseZGC" || in.Height != 720 || in.FullScreen {
		t.Errorf("saved %+v", in)
	}

	proceed, repaired := make(chan struct{}), ""
	a.repairGame = func(ctx context.Context, _ core.Dir, in core.Instance, p *launch.Progress) error {
		p.Begin("Checking files", 100)
		p.Add(30)
		<-proceed
		repaired = in.Name
		return ctx.Err()
	}
	s.click("Edit")
	s.click("Java and window")
	if a.form.tuning.window.index != windowSized || a.form.tuning.width.Text() != "1280" {
		t.Error("the form forgot the window")
	}
	s.click("Repair game files")
	s.waitFor("the repair", func() bool { return a.page == pageLibrary && s.has("Checking files, 30%") })
	if a.repair(a.library.items[0]) {
		t.Error("repairs twice at once")
	}
	a.toast = toast{}
	close(proceed)
	s.waitFor("the end", func() bool { return a.active(a.library.items[0].ID) == nil })
	if repaired != "Beans" || a.toast.bad || !strings.Contains(a.toast.text, "complete") {
		t.Errorf("repaired %q and says %q", repaired, a.toast.text)
	}
}

func TestDuplicate(t *testing.T) {
	s := newScreen(t, 1)
	a, l := s.app, &s.app.library
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096}); err != nil {
		t.Fatal(err)
	}
	l.reload(a)
	s.waitFor("the instance", func() bool { return len(l.items) == 1 })
	it := l.items[0]

	a.runs = map[string]*run{it.ID: {}}
	l.duplicate(a, it)
	if len(a.jobs) != 0 || !strings.Contains(a.toast.text, "in use") {
		t.Fatalf("copies a game that is running, and says %q", a.toast.text)
	}
	delete(a.runs, it.ID)
	key := jobKey(it.ID, "Modrinth", "sodium")
	a.begin(key, "")
	l.duplicate(a, it)
	if len(a.jobs) != 1 {
		t.Fatal("copies during an installation")
	}
	delete(a.jobs, key)

	l.duplicate(a, it)
	if a.mayClose() {
		t.Error("closes while it copies")
	}
	a.modal = nil
	s.waitFor("the copy", func() bool { return len(l.items) == 2 })
	if len(a.jobs) != 0 || !a.mayClose() {
		t.Error("the copy does not end")
	}
}

func TestFindGames(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	// This test has the file instead of a game.
	game, _ := core.Hold(filepath.Join(a.dir.InstanceDir(in.ID), "running"))
	if _, err := game.WriteString(strconv.Itoa(os.Getpid())); err != nil {
		t.Fatal(err)
	}
	a.findGames()()
	s.click("Beans")
	s.waitFor("the game", func() bool { return s.has("Stop Beans") })
	if a.library.duplicate(a, a.library.items[0]); !strings.Contains(a.toast.text, "in use") {
		t.Errorf("copies a game that is running, and says %q", a.toast.text)
	}
	game.Close()
	s.waitFor("the end", func() bool { return s.has("Play Beans") })
	if a.modal != nil {
		t.Error("the end counts as a crash")
	}
}

func TestLoaderVersion(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	var problem error
	a.loaderVersions = func(_ context.Context, l core.Loader, game string) ([]string, string, error) {
		return []string{game + "-47.4.0", game + "-47.3.0", game + "-47.2.0"}, game + "-47.3.0", problem
	}
	saved := func() core.Instance {
		t.Helper()
		s.click("Save changes")
		s.waitFor("the change", func() bool { return a.page == pageLibrary })
		list, err := a.dir.ListInstances()
		if err != nil {
			t.Fatal(err)
		}
		return list[0]
	}
	edit := func() {
		it, err := a.dir.ListInstances()
		if err != nil {
			t.Fatal(err)
		}
		openForm(a, &it[0])
		s.frame()
	}
	// Modpacks give the short number.
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.20.1", Loader: core.Forge, LoaderVersion: "47.2.0", MemoryMB: 4096}); err != nil {
		t.Fatal(err)
	}
	edit()
	s.click("Loader version: Version 47.2.0")
	s.waitFor("the versions", func() bool { return a.modal != nil })
	s.frame()
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
		s.save(out, "loader-version")
	}
	s.click("47.4.0")
	if in := saved(); in.LoaderVersion != "1.20.1-47.4.0" {
		t.Errorf("saved %+v", in)
	}

	// Another loader has other versions, and going back brings the old one.
	edit()
	a.form.choose(core.NeoForge, "1.20.1")
	if a.form.number != "" {
		t.Error("kept the version of another loader")
	}
	a.form.choose(core.Forge, "1.20.1")
	if a.form.number != "1.20.1-47.4.0" {
		t.Error("lost the version")
	}
	s.click("Loader version: Version 47.4.0")
	s.waitFor("the versions", func() bool { return a.modal != nil })
	s.click("Recommended, 47.3.0")
	if in := saved(); in.LoaderVersion != "" {
		t.Errorf("saved %+v", in)
	}

	edit()
	problem = errors.New("there is no Forge")
	s.click("Loader version: Recommended version")
	s.waitFor("the error", func() bool { return a.toast.bad })
	if a.modal != nil || a.form.asking {
		t.Error("a menu without versions")
	}

	s.click("Settings")
	s.click("New instances")
	s.click("Mod loader: None")
	s.click("Quilt")
	openForm(a, nil)
	if got, err := a.dir.LoadSettings(); err != nil || got.Loader != core.Quilt || a.form.loader != core.Quilt {
		t.Errorf("new instances get %q, %v", a.form.loader, err)
	}
}

func TestPlayTime(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.Local)
	for want, in := range map[string]core.Instance{
		"":                  {},
		"Last played today": {Played: now},
		"Played for less than a minute, last yesterday": {Played: now.AddDate(0, 0, -1), PlayedSeconds: 59},
		"Played for 1 minute, last today":               {Played: now, PlayedSeconds: 60},
		"Played for 1 h 1 min, last today":              {Played: now, PlayedSeconds: 3660},
		"Played for 2 hours, last on 5 Nov 2026":        {Played: time.Date(2026, 11, 5, 9, 0, 0, 0, time.Local), PlayedSeconds: 7200},
		"Played for 566 hours":                          {PlayedSeconds: 2039449},
	} {
		if got := playTime(in, now); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// A game may outlive the launcher that started it.
func TestMissedPlayTime(t *testing.T) {
	d := core.Dir(t.TempDir())
	in, err := d.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096, PlayedSeconds: 100})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-3 * time.Hour)
	for path, at := range map[string]time.Time{
		filepath.Join(d.InstanceDir(in.ID), "running"):        start,
		filepath.Join(d.GameDir(in.ID), "logs", "latest.log"): start.Add(time.Hour),
	} {
		if err := errors.Join(core.WriteFile(path, []byte("1")), os.Chtimes(path, at, at)); err != nil {
			t.Fatal(err)
		}
	}
	(&App{dir: d}).findGames()()
	if list, err := d.ListInstances(); err != nil || list[0].PlayedSeconds != 3700 {
		t.Errorf("saved %+v, %v", list, err)
	}
}

func TestModWarnings(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	signedIn(a, "Beans", "0123")
	starts := 0
	a.startGame = func(context.Context, core.Dir, core.Instance, launch.Player, *launch.Progress) (process, string, error) {
		starts++
		return newFakeGame(), "0.20.1", nil
	}
	in, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096})
	if err != nil {
		t.Fatal(err)
	}
	add := func(file, text string) {
		t.Helper()
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		w, err := z.Create("fabric.mod.json")
		if err == nil {
			_, err = w.Write([]byte(text))
		}
		if err := errors.Join(err, z.Close(), core.WriteFile(filepath.Join(a.dir.GameDir(in.ID), "mods", file), b.Bytes())); err != nil {
			t.Fatal(err)
		}
	}
	add("apple.jar", `{"id":"apple","name":"Apple"}`)
	add("sodium.jar", `{"id":"sodium-extra","name":"Sodium Extra","depends":{"sodium":">=0.6","fabric-api":"*"}}`)
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	s.click("Beans")
	s.waitFor("the panel", func() bool { return s.has("Play Beans") })
	picture := func(name string) {
		if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
			s.save(out, name)
		}
	}

	s.click("Play Beans")
	s.waitFor("the warning", func() bool { return a.modal != nil })
	if starts != 0 || a.active(in.ID) != nil {
		t.Fatal("started without waiting for an answer")
	}
	picture("warn-play")
	s.click("Show mods")
	s.waitFor("the problems", func() bool {
		return a.page == pageContents && len(a.contents.items) == 2 && len(a.contents.problems) == 2
	})
	if list := a.contents.shown(); list[0].File != "sodium.jar" {
		t.Error("what needs a look is not first")
	}
	picture("warn-mods")
	s.click("Find sodium")
	if a.page != pageDiscover || a.discover.query.Text() != "sodium" || a.discover.version != "1.21.1" || a.discover.loader != "fabric" {
		t.Errorf("looks for %q for %s %s", a.discover.query.Text(), a.discover.loader, a.discover.version)
	}
	a.openContents(a.library.items[0])
	// Without its own warning about an item, a problem is above the list.
	s.waitFor("the problems", func() bool { return a.contents.loaded && len(a.contents.problems) == 2 })
	a.contents.problems = append(a.contents.problems, mods.Problem{Text: "Cleanroom asks for Scalar, as some older mods crash without it.", Missing: "Scalar", Page: "https://example.com"})
	s.frame()
	if !s.has("Find Scalar") {
		t.Error("does not offer what the instance lacks")
	}
	picture("warn-instance")

	s.click("Back to instances")
	s.click("Play Beans")
	s.waitFor("the warning", func() bool { return a.modal != nil })
	s.click("Play anyway")
	if s.played() != "Beans" || starts != 1 {
		t.Fatal("did not start")
	}
	// The same problems are not told twice, not even after a restart, but others are.
	if list, err := a.dir.ListInstances(); err != nil || list[0].Accepted == "" {
		t.Errorf("not remembered: %+v, %v", list, err)
	}
	s.click("Play Beans")
	if s.played() != "Beans" || starts != 2 {
		t.Fatal("asked again")
	}
	add("berry.jar", `{"id":"berry","depends":{"minecraft":"~1.20"}}`)
	s.click("Play Beans")
	s.waitFor("the warning", func() bool { return a.modal != nil })
}

// A sign-in that fails has to say so, and not wait forever.
func TestSignInFails(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	defer func(old string) { auth.ClientID = old }(auth.ClientID)
	auth.ClientID = "" // refused before anything is asked
	a.signIn(func() { t.Error("goes on without an account") })
	s.waitFor("the reason", func() bool { return a.toast.bad })
	if a.modal != nil {
		t.Error("still waits for the browser")
	}
}

// TestCrashHelp covers what is said after a crash, and opening the log by itself.
func TestCrashHelp(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: core.MinMemory}); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	var game *fakeGame
	a.startGame = func(context.Context, core.Dir, core.Instance, launch.Player, *launch.Progress) (process, string, error) {
		game = newFakeGame()
		return game, "", nil
	}
	s.click("Beans")
	s.waitFor("the panel", func() bool { return s.has("Play Beans") })
	start := func(line string) {
		t.Helper()
		s.click("Play Beans")
		id := a.library.items[0].ID // the log can be over the buttons
		s.waitFor("the game", func() bool { r := a.active(id); return r != nil && r.game != nil })
		game.lines = append(game.lines, line)
	}
	crash := func() {
		game.end(errors.New("exit status 1"))
		s.waitFor("the crash", func() bool { return a.modal != nil && s.has("Repair game files") })
		s.frame()
	}
	out := os.Getenv("TEQUILA_SNAPSHOT")
	picture := func(name string) {
		if out == "" {
			return
		}
		was := s.size
		for _, design := range []string{"minimal", "worlds"} {
			a.settings.Design = design
			for _, size := range []image.Point{was, image.Pt(960, 620)} {
				s.size = size
				a.settings.Tabs = "top"
				if size != was {
					a.settings.Tabs = "left"
				}
				s.frame()
				s.waitFor("pictures", func() bool {
					return a.worlds.loading == 0 && time.Since(a.backdrop.changed) > blend+100*time.Millisecond
				})
				s.save(out, name+"-"+design+"-"+strconv.Itoa(size.X))
			}
		}
		a.settings.Design, a.settings.Tabs, s.size = "minimal", "top", was
		s.frame()
	}

	start("[12:00:00] [Render thread/INFO]: fine")
	if a.modal != nil {
		t.Fatal("the log opened without being asked to")
	}
	picture("crash-running")
	s.click("Log of Beans")
	if a.modal == nil {
		t.Fatal("the button beside Stop did not open the log")
	}
	s.click("Close")

	game.lines = append(game.lines, "java.lang.OutOfMemoryError: Java heap space")
	crash()
	picture("crash-memory")
	s.click("Give it 3 GB")
	s.waitFor("more memory", func() bool {
		saved, err := a.dir.ListInstances()
		return err == nil && saved[0].MemoryMB == core.MinMemory+2048
	})
	if a.modal != nil {
		t.Error("the crash stayed open after its fix")
	}

	a.settings.OpenLog = true
	start("[12:00:00] [Render thread/INFO]: fine")
	if a.modal == nil {
		t.Fatal("the log did not open with the game")
	}
	crash() // in place of the log
	if s.has("Show mods") || s.has("Use Mojang's Java") {
		t.Error("an unknown crash has a fix")
	}
	picture("crash-unknown")
	s.click("Close")
	if a.modal != nil {
		t.Fatal("the crash was stacked on the log")
	}

	start("Mixin apply for mod sodium failed")
	game.end(nil)
	s.waitFor("the end", func() bool { return a.active(a.library.items[0].ID) == nil })
	if a.modal == nil {
		t.Fatal("the log closed with the game")
	}
	a.modal, a.settings.OpenLog = nil, false

	start("Mixin apply for mod sodium failed")
	crash()
	picture("crash-mod")
	s.click("Show mods")
	if a.modal != nil || a.page != pageContents {
		t.Fatal("the mods did not open")
	}
}

// TestCloseOnPlay has the launcher close once a game runs, but never when that
// would lose something.
func TestCloseOnPlay(t *testing.T) {
	defer func(old time.Duration) { closeAfter = old }(closeAfter)
	closeAfter = 50 * time.Millisecond
	s := newScreen(t, 1)
	a := s.app
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096}); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	id := a.library.items[0].ID
	closed := 0
	a.quit = func() { closed++ }
	var game *fakeGame
	a.startGame = func(context.Context, core.Dir, core.Instance, launch.Player, *launch.Progress) (process, string, error) {
		game = newFakeGame()
		return game, "", nil
	}
	s.click("Beans")
	s.waitFor("the panel", func() bool { return s.has("Play Beans") })
	start := func() {
		t.Helper()
		s.click("Play Beans")
		s.waitFor("the game", func() bool { r := a.active(id); return r != nil && r.game != nil })
	}
	rest := func() {
		for end := time.Now().Add(4 * closeAfter); time.Now().Before(end); time.Sleep(time.Millisecond) {
			s.frame()
		}
	}

	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		a.goTo(pageSettings)
		s.frame()
		a.prefs.section.clicks[sectionFiles].Click()
		for _, size := range []image.Point{{1180, 740}, {960, 620}} {
			s.size = size
			rest()
			s.save(out, "close-setting-"+strconv.Itoa(size.X))
		}
		s.size = image.Pt(1180, 740)
		a.goTo(pageLibrary)
		rest()
	}

	start()
	rest()
	if closed != 0 {
		t.Fatal("closed without being asked to")
	}
	s.played()

	a.settings.CloseOnPlay = true
	start()
	a.jobs = map[string]*job{"other": {cancel: func() {}}}
	rest()
	if closed != 0 {
		t.Fatal("closed during a download")
	}
	a.jobs = nil
	s.played()

	start()
	game.end(errors.New("exit status 1"))
	s.waitFor("the crash", func() bool { return a.modal != nil })
	rest()
	if closed != 0 {
		t.Fatal("closed over a crash")
	}
	s.click("Close")

	start()
	s.waitFor("the launcher to close", func() bool { return closed == 1 })
	if !game.Running() {
		t.Error("the game closed too")
	}
	s.played()
}
