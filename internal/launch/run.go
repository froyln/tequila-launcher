package launch

import (
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// Player is who plays.
type Player struct {
	Name, UUID, XUID string
	// Token proves who it is to servers. Without one only worlds on this
	// computer can be played.
	Token string
	// Demo plays the trial that Mojang offers to people without the game. Only
	// the tests that start real games use it.
	Demo bool
}

// Game is an instance with everything in place.
type Game struct {
	// LoaderVersion is the version of the mod loader in use.
	LoaderVersion string

	dir       core.Dir
	instance  core.Instance
	version   version
	java      string
	client    string
	classpath []string
	natives   []string
	assets    string
	logConfig string
}

// placeholder is what versions put where a value belongs.
var placeholder = regexp.MustCompile(`\$\{\w+\}`)

// starter is a small Java program that gets the game's arguments from a pipe
// and passes them on. See starter/Starter.java.
//
//go:embed starter/starter.jar
var starter []byte

func (g *Game) starterPath() string {
	return filepath.Join(libraries(g.dir), "tequila", "starter", "starter.jar")
}

// command returns the arguments for Java, and those for the game. The first of
// the game's is the class to start. They have the player's key in them.
func (g *Game) command(p Player, natives string) (args, game []string) {
	in := g.instance
	features := map[string]bool{"is_demo_user": p.Demo, "has_custom_resolution": in.Width > 0}
	p.Name, p.Token = cmp.Or(p.Name, "Player"), cmp.Or(p.Token, "0")
	p.UUID = cmp.Or(p.UUID, "00000000000000000000000000000000")
	list := string(os.PathListSeparator)
	values := map[string]string{
		"auth_player_name": p.Name, "auth_uuid": p.UUID, "auth_access_token": p.Token, "auth_xuid": p.XUID,
		"auth_session": "token:" + p.Token + ":" + p.UUID, "clientid": "", "user_type": "msa", "user_properties": "{}",
		// Forge finds the game by this name among the files of the class path.
		"version_name": g.instance.GameVersion, "version_type": g.version.Type,
		"game_directory": g.dir.GameDir(g.instance.ID), "assets_root": assets(g.dir), "game_assets": g.assets,
		"assets_index_name": g.version.AssetIndex.ID, "natives_directory": natives, "library_directory": libraries(g.dir),
		"launcher_name": "tequila-launcher", "launcher_version": web.Version,
		"classpath": strings.Join(append(slices.Clone(g.classpath), g.client, g.starterPath()), list), "classpath_separator": list,
		"resolution_width": strconv.Itoa(in.Width), "resolution_height": strconv.Itoa(in.Height),
	}
	fill := func(s string) string {
		return placeholder.ReplaceAllStringFunc(s, func(m string) string { return values[m[2:len(m)-1]] })
	}
	add := func(to *[]string, from []argument) {
		for _, a := range from {
			if allowed(a.Rules, features) {
				for _, v := range a.Value {
					*to = append(*to, fill(v))
				}
			}
		}
	}
	args = append(args, fmt.Sprintf("-Xmx%dM", in.MemoryMB))
	if g.logConfig != "" {
		args = append(args, strings.ReplaceAll(g.version.Logging.Client.Argument, "${path}", g.logConfig))
	}
	game = []string{g.version.MainClass}
	if old := g.version.OldArguments; old != "" {
		args = append(args, "-Djava.library.path="+natives)
		add(&args, g.version.Arguments.JVM)
		args = append(args, "-cp", values["classpath"])
		if p.Demo && strings.Contains(old, "--username") { // before 1.3 there is none
			// First, as old versions of Forge overlook it at the end and would
			// start the whole game.
			game = append(game, "--demo")
		}
		for _, word := range strings.Fields(old) {
			game = append(game, fill(word))
		}
		if in.Width > 0 && g.version.modern() {
			game = append(game, "--width", values["resolution_width"], "--height", values["resolution_height"])
		}
	} else {
		add(&args, g.version.Arguments.JVM)
	}
	add(&game, g.version.Arguments.Game)
	if in.FullScreen && g.version.modern() {
		game = append(game, "--fullscreen")
	}
	return append(args, words(in.JavaOptions)...), game
}

// modern reports whether the game knows arguments for its window, which came
// with version 1.6. Before that the player's name has no word in front of it.
func (v version) modern() bool {
	return (v.Type == "release" || v.Type == "snapshot") && (v.OldArguments == "" || strings.Contains(v.OldArguments, "--username"))
}

// Process is a game that is running, or has been.
type Process struct {
	Since time.Time // when it was started

	process *os.Process

	done  chan struct{}
	err   error
	mu    sync.Mutex
	asked bool // to stop
	log   ring
}

// Start runs the game. It goes on if the launcher is closed, and Running finds
// it again.
func (g *Game) Start(p Player) (*Process, error) {
	path := runningFile(g.dir, g.instance.ID)
	hold, free := core.Hold(path)
	if !free {
		return nil, errors.New(lang.T("it is still running. Close the game first"))
	}
	defer hold.Close() // the game has it too by then
	natives := filepath.Join(g.dir.InstanceDir(g.instance.ID), "natives")
	if err := os.RemoveAll(natives); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(natives, 0o755); err != nil {
		return nil, err
	}
	for _, jar := range g.natives {
		if err := unpack(jar, natives); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(g.dir.GameDir(g.instance.ID), 0o755); err != nil {
		return nil, err
	}
	if have, err := os.ReadFile(g.starterPath()); err != nil || !bytes.Equal(have, starter) {
		if err := core.WriteFile(g.starterPath(), starter); err != nil {
			return nil, err
		}
	}
	args, game := g.command(p, natives)
	cmd := exec.Command(g.java, append(args, "tequila.Starter")...)
	cmd.Stdin = strings.NewReader(strings.Join(game, "\n"))
	cmd.Dir = g.dir.GameDir(g.instance.ID)
	detach(cmd)
	if hold != nil {
		lend(cmd, hold)
	}
	out, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = in, in
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, out.Close(), in.Close())
	}
	in.Close()
	if hold != nil {
		// Without the number the game cannot be stopped later, but it can run.
		_ = hold.Truncate(0)
		_, _ = hold.WriteAt([]byte(strconv.Itoa(cmd.Process.Pid)), 0)
	}
	r := &Process{Since: time.Now(), process: cmd.Process, done: make(chan struct{})}
	r.log.secret = p.Token
	read := make(chan struct{})
	go func() {
		defer close(read)
		defer out.Close()
		r.log.read(out)
	}()
	go func() {
		err := cmd.Wait()
		// A program that the game started may keep the pipe open.
		select {
		case <-read:
		case <-time.After(time.Second):
		}
		r.err = err
		os.Remove(path)
		close(r.done)
	}()
	return r, nil
}

// unpack takes the native libraries out of a jar.
func unpack(jar, folder string) error {
	z, err := zip.OpenReader(jar)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		if f.FileInfo().IsDir() || strings.HasPrefix(f.Name, "META-INF/") {
			continue
		}
		if err := unzip(f, folder, f.Name); err != nil {
			return err
		}
		if strings.HasPrefix(f.Name, "liblwjgl") && strings.HasSuffix(f.Name, ".so") {
			if err := easeJava(filepath.Join(folder, f.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Running reports whether the game is still open.
func (r *Process) Running() bool {
	select {
	case <-r.done:
		return false
	default:
		return true
	}
}

// Wait returns when the game has closed. The error says that it crashed, rather
// than being closed by the player or by Stop.
func (r *Process) Wait() error {
	<-r.done
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.asked {
		return nil
	}
	return r.err
}

// Stop asks the game to close, and on Windows, where it cannot be asked, ends it.
func (r *Process) Stop() error {
	r.mu.Lock()
	r.asked = true
	r.mu.Unlock()
	return stop(r.process)
}

// Kill ends a game that does not react.
func (r *Process) Kill() error {
	r.mu.Lock()
	r.asked = true
	r.mu.Unlock()
	return r.process.Kill()
}

// Log returns the newest lines the game has written, and a number that changes
// when there are more.
func (r *Process) Log() (lines []string, count int) { return r.log.get() }

// ring keeps the last lines, so a game that writes a lot does not fill memory.
type ring struct {
	mu     sync.Mutex
	lines  []string
	count  int
	secret string // never kept
}

const (
	maxLines = 4000
	maxLine  = 2000
)

func (r *ring) add(line string) {
	if len(r.secret) > 8 {
		line = strings.ReplaceAll(line, r.secret, "(hidden)")
	}
	if len(line) > maxLine {
		line = strings.ToValidUTF8(line[:maxLine], "") + "..."
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	if len(r.lines) >= maxLines*2 {
		r.lines = append(r.lines[:0:0], r.lines[maxLines:]...)
	}
	r.lines = append(r.lines, line)
}

func (r *ring) get() ([]string, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	from := max(len(r.lines)-maxLines, 0)
	return r.lines[from:len(r.lines):len(r.lines)], r.count
}

// read follows the output of the game. Mojang's settings for it write XML, of
// which only the readable parts are kept.
func (r *ring) read(from io.Reader) {
	in := bufio.NewReaderSize(from, 64<<10)
	head, inside := "", false
	for {
		line, err := in.ReadString('\n')
		if text := strings.TrimRight(line, "\r\n"); text != "" {
			mark := strings.TrimSpace(text)
			switch {
			case !inside && strings.HasPrefix(mark, "<log4j:Event "):
				head = "[" + time.Now().Format("15:04:05") + "] [" + attribute(mark, "thread") + "/" + attribute(mark, "level") + "]: "
			case !inside && strings.HasPrefix(mark, "</log4j:Event"):
				head = ""
			default:
				if !inside {
					if _, after, ok := strings.Cut(text, "<![CDATA["); ok && strings.HasPrefix(mark, "<log4j:") {
						inside, text = true, after
						if strings.HasPrefix(mark, "<log4j:Throwable") {
							head = ""
						}
					}
				}
				if inside {
					if before, _, ok := strings.Cut(text, "]]>"); ok {
						inside, text = false, before
					}
				}
				if text == "" {
					break // only the end of a message
				}
				r.add(head + strings.ReplaceAll(text, "\t", "    "))
				head = ""
			}
		}
		if err != nil {
			return
		}
	}
}

func attribute(tag, name string) string {
	_, after, _ := strings.Cut(tag, " "+name+`="`)
	value, _, _ := strings.Cut(after, `"`)
	return value
}
