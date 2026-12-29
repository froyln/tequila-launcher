// Package launch gets the game ready and runs it: it downloads Minecraft, Java
// and mod loaders, builds the command line and follows the process.
package launch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// Folders below the data folder that all instances share.
func assets(d core.Dir) string    { return filepath.Join(string(d), "assets") }
func libraries(d core.Dir) string { return filepath.Join(string(d), "libraries") }
func versions(d core.Dir) string  { return filepath.Join(string(d), "versions") }
func javas(d core.Dir) string     { return filepath.Join(string(d), "java") }

// Progress tells how far the preparation is. It is safe for use by several
// goroutines.
type Progress struct {
	mu          sync.Mutex
	step        string
	done, total int64
}

// Now returns the current step, and how many of its bytes are done. The total
// is zero when it is not known.
func (p *Progress) Now() (step string, done, total int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.step, p.done, p.total
}

// Begin starts a step of so many bytes, and Add counts them.
func (p *Progress) Begin(step string, total int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.step, p.done, p.total = step, 0, total
}

func (p *Progress) Add(n int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.done += n
}

// file is something to download.
type file struct {
	path, url, sha1 string
	size            int64 // zero if not known
	exec            bool
}

// there reports whether a file is in place. Files are only put there once their
// hash is right, so the size is enough to notice one that was cut short.
func (f file) there() bool {
	info, err := os.Stat(f.path)
	switch {
	case err != nil || !info.Mode().IsRegular():
		return false
	case f.exec && runtime.GOOS != "windows" && info.Mode()&0o100 == 0:
		return false
	case f.size == 0:
		return info.Size() > 0 || f.sha1 == emptySHA1
	}
	return info.Size() == f.size
}

const emptySHA1 = "da39a3ee5e6b4b0d3255bfef95601890afd80709"

// fetch downloads the files that are missing.
func fetch(ctx context.Context, p *Progress, step string, files []file) error {
	if repairs(ctx) {
		if err := discard(ctx, p, files); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	var missing []file
	var total int64
	for _, f := range files {
		if seen[f.path] || f.there() {
			continue
		}
		if f.url == "" {
			return fmt.Errorf(lang.T("%s is missing, and there is no address to get it from"), filepath.Base(f.path))
		}
		seen[f.path] = true
		missing = append(missing, f)
		total += f.size
	}
	if len(missing) == 0 {
		return ctx.Err()
	}
	if err := core.Room(filepath.Dir(missing[0].path), total); err != nil {
		return err
	}
	p.Begin(step, total)
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	next := make(chan file)
	var wg sync.WaitGroup
	for range min(web.Parallel, len(missing)) {
		wg.Go(func() {
			for f := range next {
				sum, err := f.sum(ctx)
				if err == nil {
					err = web.Save(ctx, f.url, f.path, sum, p.Add)
				}
				if err == nil && f.exec {
					err = os.Chmod(f.path, 0o755)
				}
				if err != nil {
					cancel(err) // the first error is the one that counts
				}
			}
		})
	}
	for _, f := range missing {
		select {
		case next <- f:
		case <-ctx.Done():
		}
	}
	close(next)
	wg.Wait()
	return context.Cause(ctx)
}

// one lets instances prepare one after another, as they share most files.
var one = make(chan struct{}, 1)

// Prepare downloads whatever an instance still needs and returns the game,
// ready to start. If the instance has no loader version yet, the best one is
// chosen and given back in the game.
func Prepare(ctx context.Context, d core.Dir, in core.Instance, p *Progress) (*Game, error) {
	if !mending.Load() {
		// One that has everything need not wait. If it fails, the reason is found
		// again below.
		p.Begin(lang.T("Reading the version"), 0)
		if g, err := prepare(web.Offline(ctx), d, in, new(Progress)); err == nil {
			p.Begin(lang.T("Starting"), 0)
			return g, nil
		}
	}
	p.Begin(lang.T("Waiting for another download"), 0)
	select {
	case one <- struct{}{}:
		defer func() { <-one }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	mark := unfinished(d)
	_ = os.WriteFile(mark, nil, 0o644) // only means that nothing is cleaned up later
	defer os.Remove(mark)
	return prepare(ctx, d, in, p)
}

func prepare(ctx context.Context, d core.Dir, in core.Instance, p *Progress) (*Game, error) {
	p.Begin(lang.T("Reading the version"), 0)
	v, err := vanilla(ctx, d, in.GameVersion)
	if err != nil {
		return nil, err
	}
	client := file{filepath.Join(versions(d), v.ID, v.ID+".jar"), v.Downloads.Client.URL, v.Downloads.Client.SHA1, v.Downloads.Client.Size, false}
	if err := fetch(ctx, p, lang.T("Downloading Minecraft"), []file{client}); err != nil {
		return nil, err
	}
	if in.Loader == core.Babric {
		// Many mods for it need Java 17, StationAPI among them. The loader and
		// the game do with 8, so whoever chooses their own Java may use that.
		// Like the game's libraries, this one is never for ARM.
		v.Java.Component = "java-runtime-beta"
	}
	g := &Game{dir: d, instance: in, client: client.path}
	getJava := func() (err error) {
		if in.Java != "" {
			g.java, err = ownJava(ctx, in.Java, v.ID, v.Java.Major)
		} else {
			g.java, err = java(ctx, d, v.Java.Component, p)
		}
		return err
	}
	early := in.Loader != core.Cleanroom // that one runs on another Java than the game
	if early {
		if err := getJava(); err != nil {
			return nil, err
		}
	}
	if in.Loader != core.Vanilla {
		loader, number, err := installLoader(ctx, d, in, setup{g.java, client.path}, p)
		if err != nil {
			return nil, err
		}
		v = v.with(loader)
		g.LoaderVersion = number
	}
	if !early {
		if err := getJava(); err != nil {
			return nil, err
		}
	}
	g.version = v

	var need []file
	for _, l := range v.Libraries {
		files, err := l.files(d)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			need = append(need, f.file)
			if f.natives {
				g.natives = append(g.natives, f.path)
			} else {
				g.classpath = append(g.classpath, f.path)
			}
		}
	}
	if l := v.Logging.Client.File; l.ID != "" {
		if !filepath.IsLocal(l.ID) {
			return nil, errBroken
		}
		g.logConfig = filepath.Join(assets(d), "log_configs", l.ID)
		need = append(need, file{g.logConfig, l.URL, l.SHA1, l.Size, false})
	}
	if err := fetch(ctx, p, lang.T("Downloading libraries"), need); err != nil {
		return nil, err
	}
	if g.assets, err = getAssets(ctx, d, v, d.GameDir(in.ID), p); err != nil {
		return nil, err
	}
	p.Begin(lang.T("Starting"), 0)
	return g, ctx.Err()
}

// partial begins the names of files that are not complete, as in web.Save.
const partial = ".part-"

// unfinished is a file that is there while something is being prepared.
func unfinished(d core.Dir) string { return filepath.Join(string(d), "unfinished") }

// CleanUp removes files that were not complete when the launcher last closed.
// It is for the start, when nothing can be under way. Usually there are none,
// and then it does not look through the thousands of others.
func CleanUp(d core.Dir) {
	mark := unfinished(d)
	if _, err := os.Lstat(mark); err != nil {
		return
	}
	for _, folder := range []string{assets(d), libraries(d), versions(d), javas(d)} {
		_ = filepath.WalkDir(folder, func(path string, e fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return nil // it is not there, or cannot be read
			case !strings.HasPrefix(e.Name(), partial) && !strings.HasPrefix(e.Name(), ".tmp-"):
				return nil
			}
			os.RemoveAll(path)
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		})
	}
	os.Remove(mark)
}

var errBroken error = lang.Error("the description of this version is broken")

// link makes a second name for a file, or a copy where that does not work.
func link(from, to string) error {
	if _, err := os.Stat(to); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if err := os.Link(from, to); err == nil || errors.Is(err, fs.ErrExist) {
		return nil
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return core.WriteFile(to, data)
}
