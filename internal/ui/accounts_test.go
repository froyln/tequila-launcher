package ui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/auth"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/crafty"
	"github.com/froyln/tequila-launcher/internal/launch"
	"github.com/froyln/tequila-launcher/internal/mojang"
)

// pngOf is a PNG of one colour.
func pngOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

// snap saves a picture of the window if screenshots are asked for.
func (s *screen) snap(name string) {
	out := os.Getenv("TEQUILA_SNAPSHOT")
	if out == "" {
		return
	}
	a := s.app
	s.waitFor("pictures", func() bool {
		return (a.slide.at == 0 || a.slide.at == 100) && a.local.loading == 0 && a.worlds.loading == 0 && time.Since(a.backdrop.changed) > blend+100*time.Millisecond
	})
	time.Sleep(600 * time.Millisecond) // for the player to turn
	s.frame()
	s.save(out, name)
	size := s.size
	tabs := a.settings.Tabs
	s.size, a.settings.Tabs = image.Pt(960, 620), "left"
	s.frame()
	time.Sleep(600 * time.Millisecond)
	s.frame()
	s.save(out, name+"-small")
	s.size, a.settings.Tabs = size, tabs
	s.frame()
}

func TestSeveralAccounts(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	defer func(old string) { auth.ClientID = old }(auth.ClientID)
	auth.ClientID = "test"
	signedIn(a, "Beans", "0123")
	a.signOut("player")
	signedIn(a, "Rice", "4567")
	var who launch.Player
	a.startGame = func(_ context.Context, _ core.Dir, _ core.Instance, p launch.Player, _ *launch.Progress) (process, string, error) {
		who = p
		return newFakeGame(), "", nil
	}
	var forgot []string
	done := make(chan struct{}, 1)
	a.forget = func(id string) error { forgot = append(forgot, id); done <- struct{}{}; return nil }
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Pot", GameVersion: "1.21.1", Loader: core.Vanilla, MemoryMB: 4096}); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })

	s.click("Account of Rice")
	s.snap("accounts-menu")
	s.click("Beans")
	if a.settings.AccountID != "0123" {
		t.Fatalf("active %q", a.settings.AccountID)
	}
	s.click("Pot")
	s.click("Play Pot")
	s.waitFor("the game", func() bool { return s.has("Stop Pot") })
	if who.UUID != "0123" || who.Name != "Beans" || who.Token != "secret of Beans" {
		t.Fatalf("played as %+v", who)
	}

	s.click("Settings")
	s.click("Account")
	s.snap("accounts-settings")
	s.click("Use")
	if a.settings.AccountID != "4567" {
		t.Fatalf("active %q", a.settings.AccountID)
	}
	s.click("Sign out") // the first one, which is not the active one
	<-done
	if len(a.settings.Accounts) != 1 || a.settings.AccountID != "4567" || len(forgot) != 1 || forgot[0] != "0123" {
		t.Fatalf("left %+v, forgot %v", a.settings.Accounts, forgot)
	}
	if _, ok := a.player.sessions["4567"]; !ok {
		t.Fatal("the other session is gone")
	}
	if kept, err := a.dir.LoadSettings(); err != nil || len(kept.Accounts) != 1 || kept.Account != "Rice" {
		t.Fatalf("saved %+v, %v", kept.Accounts, err)
	}
}

func TestSwitchWhileRenewing(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	signedIn(a, "Rice", "4567")
	signedIn(a, "Beans", "0123")
	delete(a.player.sessions, "0123")
	asked, answer := make(chan string, 1), make(chan struct{})
	a.renew = func(_ context.Context, id string) (auth.Session, error, error) {
		asked <- id
		<-answer
		return auth.Session{Account: auth.Account{Name: "Beanz", UUID: id}, Token: "new"}, nil, nil
	}
	players := make(chan launch.Player, 1)
	a.startGame = func(_ context.Context, _ core.Dir, _ core.Instance, p launch.Player, _ *launch.Progress) (process, string, error) {
		players <- p
		return newFakeGame(), "", nil
	}
	if _, err := a.dir.CreateInstance(core.Instance{Name: "Pot", GameVersion: "1.21.1", Loader: core.Vanilla, MemoryMB: 4096}); err != nil {
		t.Fatal(err)
	}
	a.library.reload(a)
	s.waitFor("the instance", func() bool { return len(a.library.items) == 1 })
	a.start(a.library.items[0])
	if id := <-asked; id != "0123" {
		t.Fatalf("renewed %q", id)
	}
	a.useAccount("4567")
	close(answer)
	if who := <-players; who.UUID != "0123" || who.Token != "new" {
		t.Fatalf("played as %+v", who)
	}
	s.waitFor("the session", func() bool { return a.player.sessions["0123"].Token == "new" })
	if a.settings.Account != "Rice" || a.player.sessions["4567"].Token != "secret of Rice" || a.settings.Accounts[2].Name != "Beanz" {
		t.Fatalf("mixed: %q %+v %+v", a.settings.Account, a.player.sessions, a.settings.Accounts)
	}
}

func TestOwnCapes(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	signedIn(a, "Rice", "4567")
	signedIn(a, "Beans", "0123")
	late := make(chan struct{})
	red, blue := pngOf(t, 64, 32, brick), pngOf(t, 64, 32, gold)
	var worn []string
	a.fetchWardrobe = func(_ context.Context, token string) (mojang.Wardrobe, error) {
		if token == "secret of Beans" {
			<-late
			return mojang.Wardrobe{Capes: []mojang.Cape{{ID: "a", Name: "Migrator", PNG: red}}}, nil
		}
		return mojang.Wardrobe{Capes: []mojang.Cape{{ID: "b", Name: "Vanilla cape", PNG: blue, Worn: true}}}, nil
	}
	a.wearCape = func(_ context.Context, token, id string) error { worn = append(worn, token+" "+id); return nil }
	a.fetchWorn = func(context.Context, string) (mojang.Worn, error) {
		return mojang.Worn{Skin: pngOf(t, 64, 64, brick), Cape: red}, nil
	}
	a.fetchPast = func(context.Context, string) (crafty.History, error) { return crafty.History{}, nil }

	s.click("Skins")
	s.click("Capes")
	a.useAccount("4567") // before Mojang has answered about Beans
	s.waitFor("the capes of Rice", func() bool { return len(a.skins.own) == 1 })
	close(late)
	a.work.Wait()
	s.frame()
	if len(a.skins.own) != 1 || a.skins.own[0].name != "Vanilla cape" {
		t.Fatalf("shows %q", a.skins.own[0].name)
	}

	// Somebody else's cape can be looked at but not worn.
	a.skins.player.SetText("Notch")
	s.click("Look up")
	s.waitFor("their cape", func() bool { return len(a.skins.capes) == 1 })
	if a.skins.capes[0].name != "Worn now" {
		t.Fatalf("cape %q", a.skins.capes[0].name)
	}
	a.skins.capes[0].click.Click()
	s.waitFor("the refusal", func() bool { return s.has("You do not own this cape") })
	s.snap("capes")
	a.skins.own[0].click.Click()
	s.waitFor("it", func() bool { return s.has("In use") && a.skins.worn != nil && a.skins.cape == a.skins.own[0] })
	s.click("No cape")
	s.click("Wear no cape")
	s.waitFor("no cape", func() bool { return !a.skins.wearing && len(worn) == 1 })
	if worn[0] != "secret of Rice " {
		t.Fatalf("sent %q", worn)
	}

	a.fetchWardrobe = func(context.Context, string) (mojang.Wardrobe, error) {
		return mojang.Wardrobe{}, errors.New("no answer")
	}
	s.click("Instances")
	s.click("Skins")
	s.waitFor("the failure", func() bool { return s.has("Try again") })
	s.snap("capes-failed")
}

func TestSkinBody(t *testing.T) {
	s := newScreen(t, 1)
	a := s.app
	var sent []bool
	var refuse error = errors.New("no")
	a.wearSkin = func(_ context.Context, token string, data []byte, slim bool) error {
		sent = append(sent, slim)
		return refuse
	}
	file := pngOf(t, 64, 64, brick)
	a.pick = func(...string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(file)), nil }
	s.click("Skins")
	s.waitFor("the folder of skins", func() bool { return a.skins.loaded })
	s.click("Choose a file")
	s.waitFor("the skin", func() bool { return a.skins.base != nil })
	if a.skins.model.Slim {
		t.Fatal("slim from the start")
	}
	s.click("Slim")
	s.frame()
	if !a.skins.model.Slim || !a.settings.SlimSkins["skin.png"] {
		t.Fatalf("the model is slim: %v, remembered %v", a.skins.model.Slim, a.settings.SlimSkins)
	}
	s.click("Use this skin")
	s.waitFor("the failure", func() bool { return a.toast.bad && !a.skins.wearing })
	if a.settings.Skin != "" || len(a.settings.RecentSkins) != 0 || len(sent) != 1 || !sent[0] {
		t.Fatalf("used %q, sent %v", a.settings.Skin, sent)
	}
	refuse, a.toast = nil, toast{}
	a.fetchWardrobe = func(context.Context, string) (mojang.Wardrobe, error) {
		return mojang.Wardrobe{Skin: file, Slim: true}, nil
	}
	s.click("Use this skin")
	s.waitFor("it to be worn", func() bool { return s.has("In use") })
	if a.settings.Skin != "skin.png" {
		t.Fatalf("used %q", a.settings.Skin)
	}
	s.snap("skins-body")
	s.click("Normal")
	s.frame()
	if !s.has("Use this skin") || a.skins.model.Slim {
		t.Fatal("cannot put it on with the other body")
	}

	// Signed out it is only saved.
	a.settings.Account, a.settings.AccountID, a.settings.Accounts = "", "", nil
	s.click("Use this skin")
	s.frame()
	if len(sent) != 2 || a.settings.SkinSlim == nil || *a.settings.SkinSlim {
		t.Fatalf("sent %v", sent)
	}
	s.snap("skins-signed-out")
}
