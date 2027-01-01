package launch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

var runtimesURL = "https://launchermeta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"

// platforms are Mojang's names for this computer in the list of Java versions,
// best first.
func platforms() []string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		return []string{"linux"}
	case "linux/386":
		return []string{"linux-i386"}
	case "windows/amd64":
		return []string{"windows-x64"}
	case "windows/386":
		return []string{"windows-x86"}
	case "windows/arm64":
		return []string{"windows-arm64", "windows-x64"}
	case "darwin/amd64":
		return []string{"mac-os"}
	case "darwin/arm64": // the system can run programs for Intel too
		return []string{"mac-os-arm64", "mac-os"}
	}
	return nil
}

// javaProgram is where a runtime keeps its program.
func javaProgram(home string) string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(home, "bin", "javaw.exe")
	case "darwin":
		return filepath.Join(home, "jre.bundle", "Contents", "Home", "bin", "java")
	}
	return filepath.Join(home, "bin", "java")
}

// runtimeFiles lists what a Java runtime is made of.
type runtimeFiles struct {
	Files map[string]struct {
		Type       string `json:"type"` // file, directory or link
		Executable bool   `json:"executable"`
		Target     string `json:"target"`
		Downloads  struct {
			Raw remote `json:"raw"`
		} `json:"downloads"`
	} `json:"files"`
}

// java returns the program of the Java that Mojang made for a version, after
// downloading it if needed.
func java(ctx context.Context, d core.Dir, component string, p *Progress) (string, error) {
	if component == "" {
		component = "jre-legacy"
	}
	if filepath.Base(component) != component || !filepath.IsLocal(component) {
		return "", errBroken
	}
	home, list := filepath.Join(javas(d), component), filepath.Join(javas(d), component+".json")
	var r runtimeFiles
	err := core.ReadJSON(list, &r)
	if whole := err == nil && len(r.Files) > 0; !whole || repairs(ctx) { // a repair also brings a newer release
		var all map[string]map[string][]struct {
			Manifest remote `json:"manifest"`
		}
		if err := web.JSON(ctx, runtimesURL, &all); err != nil {
			return "", err
		}
		var from remote
		for _, name := range platforms() {
			if found := all[name][component]; len(found) > 0 {
				from = found[0].Manifest
				break
			}
		}
		if from.URL == "" && !whole {
			return "", fmt.Errorf(lang.T("Mojang has no Java for this version of Minecraft on %s %s"), runtime.GOOS, runtime.GOARCH)
		}
		have, err := core.HashFile(ctx, list)
		if !whole || from.URL != "" && (err != nil || !strings.EqualFold(have, from.SHA1)) {
			// Files of another release can have the same size and would be kept. Java
			// does not start with a mixture.
			if err := errors.Join(os.RemoveAll(list), os.RemoveAll(home)); err != nil {
				return "", err
			}
			if err := web.Save(ctx, from.URL, list, from.SHA1, func(int64) {}); err != nil {
				return "", err
			}
			r = runtimeFiles{}
			if err := core.ReadJSON(list, &r); err != nil {
				return "", err
			}
		}
	}
	var files []file
	links := map[string]string{}
	for name, f := range r.Files {
		local := filepath.FromSlash(name)
		if !filepath.IsLocal(local) {
			return "", errBroken
		}
		to := filepath.Join(home, local)
		switch f.Type {
		case "directory":
			if err := os.MkdirAll(to, 0o755); err != nil {
				return "", err
			}
		case "file":
			raw := f.Downloads.Raw
			files = append(files, file{to, raw.URL, raw.SHA1, raw.Size, f.Executable})
		case "link":
			if !filepath.IsLocal(filepath.Join(filepath.Dir(local), filepath.FromSlash(f.Target))) {
				return "", errBroken
			}
			links[to] = f.Target
		}
	}
	if err := fetch(ctx, p, lang.T("Downloading Java"), files); err != nil {
		return "", err
	}
	for at, target := range links {
		if _, err := os.Lstat(at); err == nil {
			continue
		}
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.Symlink(target, at)); err != nil {
			return "", err
		}
	}
	program := javaProgram(home)
	if _, err := os.Stat(program); err != nil {
		return "", errors.New(lang.T("the Java that Mojang sent has no program in it"))
	}
	return program, nil
}
