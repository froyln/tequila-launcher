// Package update puts a newer version of the launcher in the place of the one
// that is running.
package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// Page is where a person can get the newest version.
const Page = "https://github.com/froyln/tequila-launcher/releases/latest"

var latestURL = "https://api.github.com/repos/froyln/tequila-launcher/releases/latest" // tests replace it

const (
	name = "tequila-launcher"
	// work is how the folders beside the program start in which a version is
	// prepared, and in which the old one stays until it can be deleted.
	work = ".tequila-update-"
)

// Release is a version of the launcher.
type Release struct {
	Version string
	// The file for this system, if there is one, and its SHA-256.
	URL, Sum string
	Size     int64
}

// Fits reports whether the release has a file for this system.
func (r Release) Fits() bool { return r.URL != "" && r.Sum != "" }

// asset is the name that packaging/build.sh gives the file for this system.
func asset(version string) string {
	switch runtime.GOOS {
	case "windows":
		return "Tequila-" + version + "-windows-" + runtime.GOARCH + ".exe"
	case "darwin":
		return "Tequila-" + version + "-macos-" + runtime.GOARCH + ".zip"
	}
	return name + "-" + version + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
}

// Newest asks GitHub for the newest version.
func Newest(ctx context.Context) (Release, error) {
	var found struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"assets"`
	}
	if err := web.JSON(ctx, latestURL, &found); err != nil {
		return Release{}, err
	}
	r := Release{Version: strings.TrimPrefix(found.Tag, "v")}
	for _, a := range found.Assets {
		if sum, ok := strings.CutPrefix(a.Digest, "sha256:"); ok && a.Name == asset(r.Version) {
			r.URL, r.Sum, r.Size = a.URL, sum, a.Size
		}
	}
	return r, nil
}

// program is the file that runs, without links to it.
func program() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(p); err == nil { // fails on some drives of Windows
		p = real
	}
	return p, nil
}

// target is what has to be replaced to update a program: itself, or on macOS
// the folder that the Finder shows as one. It is empty if there is no such.
func target(program string) string {
	switch runtime.GOOS {
	case "darwin":
		app := filepath.Dir(filepath.Dir(filepath.Dir(program)))
		if filepath.Ext(app) != ".app" {
			return ""
		}
		return app
	case "windows":
		return program
	}
	// What is there belongs to the packages of the system.
	if strings.HasPrefix(program, "/usr/") && !strings.HasPrefix(program, "/usr/local/") {
		return ""
	}
	return program
}

// Possible reports whether the launcher can replace itself: not if it came as a
// package of the system, or is where the user may not write.
func Possible() bool {
	p, err := program()
	if err != nil || target(p) == "" {
		return false
	}
	dir, err := os.MkdirTemp(filepath.Dir(target(p)), work+"*")
	if err != nil {
		return false
	}
	os.Remove(dir)
	return true
}

// swapping is held while the program is exchanged.
var swapping sync.Mutex

// Finish waits until the program is whole and keeps it so. It is for the end of
// the launcher, which must not come between moving the old one and the new.
func Finish() { swapping.Lock() }

// Install replaces the launcher with a release. The one that runs goes on, and
// the new one is there at the next start. Got is told about what arrives.
func Install(ctx context.Context, r Release, got func(bytes int64)) error {
	p, err := program()
	if err != nil {
		return err
	}
	return install(ctx, r, p, got)
}

func install(ctx context.Context, r Release, program string, got func(int64)) error {
	at := target(program)
	if at == "" || !r.Fits() {
		return errors.New(lang.T("there is no file for this computer"))
	}
	dir, err := os.MkdirTemp(filepath.Dir(at), work+"*") // on the same disk, so that it can be renamed
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) // Windows keeps the old program until it ends, see CleanUp

	file := filepath.Join(dir, asset(r.Version))
	if err := web.Save(ctx, r.URL, file, "", got); err != nil {
		return err
	}
	if sum, err := hash(file); err != nil {
		return err
	} else if !strings.EqualFold(sum, r.Sum) {
		return errors.New(lang.T("the download arrived damaged"))
	}
	fresh, start := file, file
	switch runtime.GOOS {
	case "windows":
	case "darwin":
		fresh = filepath.Join(dir, "Tequila.app")
		start = filepath.Join(fresh, "Contents", "MacOS", name)
		err = unzip(file, dir)
	default:
		fresh = filepath.Join(dir, name)
		start = fresh
		err = untar(file, name+"/bin/"+name, fresh)
	}
	if err != nil {
		return err
	}
	if err := try(ctx, start, r.Version); err != nil {
		return err
	}
	swapping.Lock()
	defer swapping.Unlock()
	return swap(fresh, at, filepath.Join(dir, "old"))
}

// try makes sure that a new program starts on this system.
func try(ctx context.Context, program, version string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute) // some systems look for viruses first
	defer cancel()
	out, err := exec.CommandContext(ctx, program, "--version").Output()
	if ctx.Err() == context.Canceled {
		return ctx.Err()
	}
	if err != nil || strings.TrimSpace(string(out)) != version {
		return errors.New(lang.T("the new version does not start on this computer"))
	}
	return nil
}

// swap puts fresh in the place of at. Where that cannot be done in one step, as
// with a running program on Windows or a folder, the old one moves away first
// and comes back if something is wrong.
func swap(fresh, at, old string) error {
	if os.Rename(fresh, at) == nil {
		return nil
	}
	if err := os.Rename(at, old); err != nil {
		return err
	}
	err := os.Rename(fresh, at)
	if err != nil {
		err = errors.Join(err, os.Rename(old, at))
	}
	return err
}

func hash(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

// untar takes one file out of a package.
func untar(file, want, to string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	for r := tar.NewReader(z); ; {
		h, err := r.Next()
		if err != nil {
			return err
		}
		if path.Clean(h.Name) == want && h.Typeflag == tar.TypeReg {
			return write(to, r, 0o755)
		}
	}
}

// unzip unpacks an app for macOS.
func unzip(file, dir string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		to := filepath.Join(dir, filepath.FromSlash(f.Name))
		switch mode := f.Mode(); {
		case !filepath.IsLocal(f.Name):
			return errors.New(lang.T("the download arrived damaged"))
		case mode.IsDir():
			err = os.MkdirAll(to, 0o755)
		case mode.IsRegular():
			var r io.ReadCloser
			if r, err = f.Open(); err == nil {
				err = errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), write(to, r, mode.Perm()|0o600), r.Close())
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func write(path string, r io.Reader, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Sync(), f.Close()) // a power cut must not leave it empty
}

// Restart starts the program that is now in the place of this one, which has to
// end right after.
func Restart() error {
	p, err := program()
	if err != nil {
		return err
	}
	if runtime.GOOS == "linux" {
		// The same process goes on, as some desktops end all that a program
		// has started together with it.
		return syscall.Exec(p, append([]string{p}, os.Args[1:]...), os.Environ())
	}
	return exec.Command(p, os.Args[1:]...).Start()
}

// CleanUp deletes what an update has left, which on Windows is the old program.
func CleanUp() {
	p, err := program()
	if err != nil || target(p) == "" {
		return
	}
	dir := filepath.Dir(target(p))
	for range 5 { // the old one may be about to end
		left := false
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			if f.IsDir() && strings.HasPrefix(f.Name(), work) && os.RemoveAll(filepath.Join(dir, f.Name())) != nil {
				left = true
			}
		}
		if !left {
			return
		}
		time.Sleep(2 * time.Second)
	}
}
