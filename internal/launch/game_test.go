package launch

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/modrinth"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// TestGame installs real games and starts them as demos, each until it has
// drawn its pictures. TEQUILA_GAMES lists them, such as
// "1.21.1 fabric, 1.20.1 forge 47.2.0, 1.12.2".
func TestGame(t *testing.T) {
	games := os.Getenv("TEQUILA_GAMES")
	if games == "" {
		t.Skip("set TEQUILA_GAMES to versions and mod loaders to download and start them")
	}
	d := core.Dir(t.TempDir())
	if keep := os.Getenv("TEQUILA_GAMES_HOME"); keep != "" { // to download only once
		d = core.Dir(keep)
	}
	for game := range strings.SplitSeq(games, ",") {
		words := strings.Fields(game)
		var wanted []string // slugs at Modrinth, such as in "1.21.1 fabric +sodium"
		words = slices.DeleteFunc(words, func(w string) bool {
			slug, ok := strings.CutPrefix(w, "+")
			if ok {
				wanted = append(wanted, slug)
			}
			return ok
		})
		in := core.Instance{Name: strings.Join(words, " "), GameVersion: words[0], Loader: core.Vanilla, MemoryMB: 2048}
		if len(words) > 1 {
			in.Loader = core.Loader(words[1])
		}
		if len(words) > 2 {
			in.LoaderVersion = words[2]
		}
		t.Run(in.Name, func(t *testing.T) { startGame(t, d, in, wanted) })
	}
}

// drawn is what the game logs shortly before it shows its first screen.
var drawn = regexp.MustCompile(`Created: \d+x\d+\S* \S*(textures|\.png)-atlas|\nOpenAL initialized`) // the last is for Beta

func startGame(t *testing.T, d core.Dir, in core.Instance, wanted []string) {
	in, err := d.CreateInstance(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range wanted {
		p, err := modrinth.Client{}.Project(t.Context(), slug)
		if err != nil {
			t.Fatal(slug, err)
		}
		items, err := mods.Install(t.Context(), d, modrinth.Client{}, in, []mods.Want{{Kind: content.Mod, Project: p}}, &mods.Job{})
		if err != nil {
			t.Fatal(slug, err)
		}
		for _, it := range items {
			t.Logf("%s brings %s", slug, it.File)
		}
	}
	problems, err := mods.Check(t.Context(), d, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Log("warning:", p.Text)
	}
	began := time.Now()
	g, err := Prepare(t.Context(), d, in, &Progress{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("installed in %v with loader %q and %s", time.Since(began).Round(time.Second), g.LoaderVersion, g.java)
	if gl := os.Getenv("TEQUILA_OPENGL"); gl != "" { // for computers without a graphics card
		files, _ := filepath.Glob(filepath.Join(gl, "*.dll"))
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err == nil {
				err = os.WriteFile(filepath.Join(filepath.Dir(g.java), filepath.Base(f)), data, 0o755)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}

	began = time.Now()
	r, err := g.Start(Player{Demo: true})
	if err != nil {
		t.Fatal(err)
	}
	log := func() string {
		lines, _ := r.Log()
		return strings.Join(lines, "\n")
	}
	for !drawn.MatchString(log()) && r.Running() && time.Since(began) < 4*time.Minute {
		time.Sleep(time.Second)
	}
	t.Logf("waited %v", time.Since(began).Round(time.Second))
	for end := time.Now().Add(20 * time.Second); r.Running() && time.Now().Before(end); {
		time.Sleep(time.Second)
	}
	if folder := os.Getenv("TEQUILA_SHOTS"); folder != "" {
		picture := filepath.Join(folder, in.ID+".png")
		if out, err := screenshot(picture).CombinedOutput(); err != nil {
			t.Logf("no screenshot: %v %s", err, out)
		}
		if err := os.WriteFile(filepath.Join(folder, in.ID+".log"), []byte(log()), 0o644); err != nil {
			t.Error(err)
		}
	}
	if !r.Running() {
		t.Errorf("the game closed by itself: %v", r.Wait())
	} else if !drawn.MatchString(log()) {
		t.Error("the game is not ready yet")
	}
	if t.Failed() {
		all := log()
		t.Log(all[max(0, len(all)-4000):])
	}
	r.Stop()
	select {
	case <-r.done:
	case <-time.After(20 * time.Second):
		t.Error("the game does not stop")
		r.Kill()
	}
}

func screenshot(file string) *exec.Cmd {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("powershell", "-Command", `Add-Type -A System.Windows.Forms,System.Drawing
			$b = [Windows.Forms.Screen]::PrimaryScreen.Bounds
			$p = New-Object Drawing.Bitmap $b.Width,$b.Height
			[Drawing.Graphics]::FromImage($p).CopyFromScreen(0, 0, 0, 0, $p.Size)
			$p.Save('`+file+`')`)
	case "darwin":
		return exec.Command("screencapture", "-x", file)
	}
	return exec.Command("import", "-window", "root", file)
}
