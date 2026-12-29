package launch

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// installerProfile is the plan inside the installers of Forge and NeoForge.
type installerProfile struct {
	JSON      string    `json:"json"`
	JVM       []string  `json:"jvmArgs"` // for Cleanroom
	Path      string    `json:"path"`
	Libraries []library `json:"libraries"`
	Data      map[string]struct {
		Client string `json:"client"`
	} `json:"data"`
	Processors []processor `json:"processors"`

	// Before 2020 the installer had the description in it, and one library.
	Old     version `json:"versionInfo"`
	Install struct {
		Path     string `json:"path"`
		FilePath string `json:"filePath"`
	} `json:"install"`
}

// onMac makes the game use the first thread, as LWJGL 3 has to on macOS.
// Mojang's own versions say so themselves.
var onMac = func() (a argument) {
	a.Rules, a.Value = []rule{{Action: "allow"}}, []string{"-XstartOnFirstThread"}
	a.Rules[0].OS.Name = "osx"
	return a
}()

// processor is a program that makes part of the patched game.
type processor struct {
	Sides     []string `json:"sides"`
	Jar       string   `json:"jar"`
	Classpath []string `json:"classpath"`
	Args      []string `json:"args"`
}

// runInstaller does the work of Forge's and NeoForge's installers, without
// their window. The loaders patch the game on the user's computer, as Mojang's
// files may not be passed on.
func runInstaller(ctx context.Context, d core.Dir, l core.Loader, game, number string, s setup, p *Progress) (installed, error) {
	var done installed
	base, artifact := forgeMaven+"net/minecraftforge/", "forge"
	switch l {
	case core.Cleanroom:
		base, artifact = cleanMaven+"releases/com/cleanroommc/", "cleanroom"
	case core.NeoForge:
		base = neoForgeMaven + "net/neoforged/"
		artifact, _ = neoForgeFor(game)
	}
	name := fmt.Sprintf("%s-%s-installer.jar", artifact, number)
	link := base + artifact + "/" + number + "/" + name
	sum, err := web.Get(ctx, link+".sha1", 1<<10)
	if err != nil {
		var status *web.StatusError
		if errors.As(err, &status) && status.Code == 404 {
			return done, fmt.Errorf(lang.T("%s for Minecraft %s is too old to install"), l, game)
		}
		return done, err
	}
	work, err := os.MkdirTemp(versions(d), partial+"install-*")
	if err != nil {
		return done, err
	}
	defer os.RemoveAll(work)
	installer := filepath.Join(work, "installer.jar")
	if err := fetch(ctx, p, lang.T("Downloading %s", l.String()), []file{{path: installer, url: link, sha1: strings.TrimSpace(string(sum))}}); err != nil {
		return done, err
	}
	z, err := zip.OpenReader(installer)
	if err != nil {
		return done, err
	}
	defer z.Close()

	var plan installerProfile
	if err := readZipJSON(&z.Reader, "install_profile.json", &plan); err != nil {
		return done, err
	}
	if plan.Install.FilePath != "" {
		return oldInstaller(d, &z.Reader, plan)
	}
	if plan.JSON == "" {
		return done, fmt.Errorf(lang.T("%s for Minecraft %s is too old to install"), l, game)
	}
	if err := readZipJSON(&z.Reader, plan.JSON, &done.Version); err != nil {
		return done, err
	}
	if l == core.Cleanroom {
		if done.Version.Parent != "" {
			return done, fmt.Errorf(lang.T("%s %s is too old to install. Choose a newer version of it"), l, number)
		}
		done.Version.Whole = true
		done.Version.Arguments.JVM = append(done.Version.Arguments.JVM, argument{Value: plan.JVM}, onMac)
	}

	// Some libraries are in the installer itself.
	for _, f := range z.File {
		if rest, ok := strings.CutPrefix(f.Name, "maven/"); ok && !f.FileInfo().IsDir() {
			if err := unzip(f, libraries(d), rest); err != nil {
				return done, err
			}
		}
	}
	var need []file
	for _, lib := range append(plan.Libraries, done.Version.Libraries...) {
		files, err := lib.files(d)
		if err != nil {
			return done, err
		}
		for _, f := range files {
			// Without an address it is one that a processor is going to make.
			if f.url != "" {
				need = append(need, f.file)
			} else if l == core.Cleanroom { // or it was in the installer
				at, err := filepath.Rel(libraries(d), f.path)
				if err != nil {
					return done, err
				}
				done.Made = append(done.Made, at)
			}
		}
	}
	if err := fetch(ctx, p, lang.T("Downloading %s", l.String()), need); err != nil {
		return done, err
	}

	values := map[string]string{
		"SIDE": "client", "MINECRAFT_JAR": s.client, "MINECRAFT_VERSION": game,
		"ROOT": string(d), "INSTALLER": installer, "LIBRARY_DIR": libraries(d),
	}
	for key, v := range plan.Data {
		value := v.Client
		switch {
		case strings.HasPrefix(value, "["):
			p, err := mavenPath(strings.Trim(value, "[]"))
			if err != nil {
				return done, err
			}
			values[key] = filepath.Join(libraries(d), filepath.FromSlash(p))
			done.Made = append(done.Made, filepath.FromSlash(p))
		case strings.HasPrefix(value, "'"):
			values[key] = strings.Trim(value, "'")
		default:
			name := strings.TrimPrefix(value, "/")
			f, err := findZip(&z.Reader, name)
			if err == nil {
				err = unzip(f, filepath.Join(work, "data"), name)
			}
			if err != nil {
				return done, err
			}
			values[key] = filepath.Join(work, "data", filepath.FromSlash(name))
		}
	}
	var steps []processor
	for _, step := range plan.Processors {
		if len(step.Sides) == 0 || strings.Contains(strings.Join(step.Sides, " "), "client") {
			steps = append(steps, step)
		}
	}
	p.Begin(lang.T("Installing %s", l.String()), int64(len(steps)))
	for _, step := range steps {
		if err := step.run(ctx, d, s.java, work, values); err != nil {
			return done, fmt.Errorf(lang.T("%s could not be installed: %w"), l, err)
		}
		p.Add(1)
	}
	// Remember what is there now. Not every step makes what it names.
	made := done.Made[:0]
	for _, name := range done.Made {
		if (file{path: filepath.Join(libraries(d), name)}).there() {
			made = append(made, name)
		}
	}
	done.Made = made
	return done, nil
}

// run starts a processor and waits for it.
func (step processor) run(ctx context.Context, d core.Dir, java, work string, values map[string]string) error {
	find := func(name string) (string, error) {
		p, err := mavenPath(name)
		return filepath.Join(libraries(d), filepath.FromSlash(p)), err
	}
	jar, err := find(step.Jar)
	if err != nil {
		return err
	}
	main, err := mainClass(jar)
	if err != nil {
		return err
	}
	classpath := []string{jar}
	for _, name := range step.Classpath {
		p, err := find(name)
		if err != nil {
			return err
		}
		classpath = append(classpath, p)
	}
	args := []string{"-cp", strings.Join(classpath, string(os.PathListSeparator)), main}
	for _, a := range step.Args {
		if strings.HasPrefix(a, "[") && strings.HasSuffix(a, "]") {
			p, err := find(strings.Trim(a, "[]"))
			if err != nil {
				return err
			}
			a = p
		} else {
			for key, v := range values {
				a = strings.ReplaceAll(a, "{"+key+"}", v)
			}
		}
		args = append(args, a)
	}
	cmd := exec.CommandContext(ctx, java, args...)
	cmd.Dir = work
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return fmt.Errorf(lang.T("%w. %s"), err, strings.TrimSpace(lines[len(lines)-1]))
	}
	return nil
}

// oldInstaller handles installers from before 2020, which only add libraries.
func oldInstaller(d core.Dir, z *zip.Reader, plan installerProfile) (installed, error) {
	done := installed{Version: plan.Old}
	p, err := mavenPath(plan.Install.Path)
	if err != nil {
		return done, err
	}
	f, err := findZip(z, plan.Install.FilePath)
	if err != nil {
		return done, err
	}
	if err := unzip(f, libraries(d), p); err != nil {
		return done, err
	}
	done.Made = []string{filepath.FromSlash(p)}
	for i := range done.Version.Libraries {
		l := &done.Version.Libraries[i]
		if strings.Contains(l.URL, "files.minecraftforge.net") {
			l.URL = forgeMaven // where these moved to
		}
	}
	return done, nil
}

func findZip(z *zip.Reader, name string) (*zip.File, error) {
	for _, f := range z.File {
		if f.Name == name {
			return f, nil
		}
	}
	return nil, fmt.Errorf(lang.T("the installer has no %s"), path.Base(name))
}

func readZipJSON(z *zip.Reader, name string, v any) error {
	f, err := findZip(z, strings.TrimPrefix(name, "/"))
	if err != nil {
		return err
	}
	data, err := readZip(f)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

const maxUnzip = 256 << 20

func readZip(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, maxUnzip+1))
	if err == nil && len(data) > maxUnzip {
		err = errors.New(lang.T("%s is too large", path.Base(f.Name)))
	}
	return data, err
}

// unzip writes a file from an archive to a name below folder.
func unzip(f *zip.File, folder, name string) error {
	local := filepath.FromSlash(name)
	if !filepath.IsLocal(local) {
		return errBroken
	}
	data, err := readZip(f)
	if err != nil {
		return err
	}
	return core.WriteFile(filepath.Join(folder, local), data)
}

// mainClass reads which class a jar starts with.
func mainClass(jar string) (string, error) {
	z, err := zip.OpenReader(jar)
	if err != nil {
		return "", err
	}
	defer z.Close()
	f, err := findZip(&z.Reader, "META-INF/MANIFEST.MF")
	if err != nil {
		return "", err
	}
	data, err := readZip(f)
	if err != nil {
		return "", err
	}
	// Long lines go on in the next one, after a space.
	data = bytes.ReplaceAll(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), []byte("\n "), nil)
	for line := range strings.Lines(string(data)) {
		if v, ok := strings.CutPrefix(line, "Main-Class:"); ok {
			return strings.TrimSpace(v), nil
		}
	}
	return "", errors.New(lang.T("%s cannot be started", filepath.Base(jar)))
}
