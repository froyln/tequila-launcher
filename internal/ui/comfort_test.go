package ui

import (
	"os"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/froyln/tequila-launcher/internal/auth"
	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
)

// TestUnsaved leaves the form in every way there is.
func TestUnsaved(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096}); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	s.click("Beans")
	s.click("Edit")
	s.press(key.NameEscape)
	if a.modal != nil || a.page != pageLibrary {
		t.Fatal("asks although nothing was changed")
	}
	quits := 0
	a.quit = func() {
		if a.mayClose() {
			quits++
		}
	}
	ways := map[string]func(){
		"Escape":      func() { s.press(key.NameEscape) },
		"Cancel":      func() { s.click("Cancel") },
		"a tab":       func() { s.click("Skins") },
		"the account": func() { s.click("Account of Player"); s.click("Manage accounts") },
		"closing":     func() { a.mayClose(); s.frame() },
	}
	for name, leave := range ways {
		a.goTo(pageLibrary)
		openForm(a, &a.library.items[0].Instance)
		s.frame()
		s.click("More memory")
		leave()
		if a.modal == nil || a.page != pageForm {
			t.Fatalf("%s loses changes without a question", name)
		}
		s.click("Keep editing")
		if a.modal != nil || a.page != pageForm || a.form.mb != 4096+memoryStep {
			t.Fatalf("%s: the changes are gone", name)
		}
		leave()
		s.click("Leave")
		if a.modal != nil || a.page == pageForm {
			t.Fatalf("%s: still on the form", name)
		}
	}
	if quits != 1 || a.library.items[0].MemoryMB != 4096 {
		t.Errorf("closed %d times, memory %d", quits, a.library.items[0].MemoryMB)
	}

	// The version that a new instance starts with is no change by the user.
	openForm(a, nil)
	s.waitFor("versions or an error", func() bool { return a.form.version != "" || a.form.err != nil })
	if a.unsaved() {
		t.Error("a new form counts as changed")
	}
}

func TestFirstStart(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	a.places = func() []string { return nil }
	a.sites = []content.Source{packSite{}}
	s.click("Import from another launcher")
	if a.page != pageImport {
		t.Fatal("does not lead to the import")
	}
	s.click("Instances")
	s.click("Browse modpacks")
	if a.page != pageDiscover || a.discover.kindNow(a) != content.Modpack {
		t.Fatal("does not lead to modpacks")
	}
}

// TestNotPlayable tells before the click on Play that nobody can sign in.
func TestNotPlayable(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	defer func(old string) { auth.ClientID = old }(auth.ClientID)
	a.settings.Account, a.settings.AccountID, a.settings.Accounts, auth.ClientID = "", "", nil, ""
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Beans", GameVersion: "1.21.1", Loader: core.Fabric, MemoryMB: 4096}); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	s.click("Beans")
	s.waitFor("the panel", func() bool { return a.slide.at == 100 })
	if !s.has("Nobody can sign in yet, as Mojang has to approve Tequila first.") || s.has("Sign in with Microsoft") {
		t.Error("does not say that nobody can play")
	}
	if out := os.Getenv("TEQUILA_SNAPSHOT"); out != "" {
		s.waitFor("pictures", func() bool { return a.worlds.loading == 0 })
		s.save(out, "not-playable")
	}
	auth.ClientID = "test"
	s.frame()
	if !s.has("Asks you to sign in first.") || !s.has("Sign in with Microsoft") {
		t.Error("does not say that signing in comes first")
	}
}

// TestHint rests the mouse on a button without words.
func TestHint(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	openForm(a, nil)
	s.frame()
	count := func() (n int) {
		s.frame()
		for _, node := range s.router.AppendSemantics(nil) {
			if node.Desc.Label == "More memory" {
				n++
			}
		}
		return n
	}
	before := count()
	s.point("More memory", pointer.Move)
	if count() != before {
		t.Fatal("the hint does not wait")
	}
	time.Sleep(hintAfter)
	if count() != before+1 {
		t.Fatal("there is no hint")
	}
	s.quiet()
	s.point("Cancel", pointer.Move)
	if count() != before {
		t.Fatal("the hint stays")
	}
}

func TestLogLines(t *testing.T) {
	log := []string{"start", "[x/ERROR]: harmless", "java.lang.Exception: same", "at a", "[x/FATAL]: end", "bye"}
	for _, c := range []struct {
		after int
		find  string
		want  int
	}{{-1, "", 1}, {1, "", 4}, {4, "", 1}, {-1, "BYE", 5}, {5, "bye", 5}, {-9, "a", 0}, {-1, "nothing", -1}} {
		if got := nextLine(log, c.after, c.find); got != c.want {
			t.Errorf("after %d, %q: %d, want %d", c.after, c.find, got, c.want)
		}
	}
	if nextLine(nil, -1, "") != -1 || cause([]string{"fine"}) != -1 {
		t.Error("finds something in nothing")
	}
	if cause(log) != 1 || cause(append(log, "---- Minecraft Crash Report ----")) != 6 {
		t.Error("starts at the wrong line")
	}
}
