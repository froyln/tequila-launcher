package launch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/mojang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// version is Mojang's description of a version. Mod loaders use the same form
// for what they add.
type version struct {
	ID         string `json:"id"`
	Parent     string `json:"inheritsFrom,omitempty"`
	Whole      bool   `json:"whole,omitempty"` // a loader that brings all libraries of the game
	Type       string `json:"type"`
	MainClass  string `json:"mainClass"`
	Assets     string `json:"assets"`
	AssetIndex struct {
		ID string `json:"id"`
		remote
	} `json:"assetIndex"`
	Downloads struct {
		Client remote `json:"client"`
	} `json:"downloads"`
	Java struct {
		Component string `json:"component"`
		Major     int    `json:"majorVersion"`
	} `json:"javaVersion"`
	Libraries []library `json:"libraries"`
	Logging   struct {
		Client struct {
			Argument string `json:"argument"`
			File     struct {
				ID string `json:"id"`
				remote
			} `json:"file"`
		} `json:"client"`
	} `json:"logging"`
	Arguments struct {
		Game []argument `json:"game"`
		JVM  []argument `json:"jvm"`
	} `json:"arguments"`
	OldArguments string `json:"minecraftArguments"` // before 1.13
}

type remote struct {
	Path string `json:"path,omitempty"`
	URL  string `json:"url"`
	SHA1 string `json:"sha1"`
	Size int64  `json:"size"`
}

// rule allows or forbids something on some systems.
type rule struct {
	Action string `json:"action"`
	OS     struct {
		Name string `json:"name"`
		Arch string `json:"arch"`
	} `json:"os"`
	Features map[string]bool `json:"features"`
}

// allowed applies rules in order. The last one that fits decides.
func allowed(rules []rule, features map[string]bool) bool {
	ok := len(rules) == 0
	for _, r := range rules {
		fits := (r.OS.Name == "" || r.OS.Name == system()) && (r.OS.Arch == "" || sameArch(r.OS.Arch))
		for name, want := range r.Features {
			fits = fits && features[name] == want
		}
		if fits {
			ok = r.Action == "allow"
		}
	}
	return ok
}

// system and arch are Mojang's names for the computer.
func system() string {
	if runtime.GOOS == "darwin" {
		return "osx"
	}
	return runtime.GOOS
}

func sameArch(name string) bool {
	switch name { // besides Mojang's, there are the names of other projects
	case "x86_64", "x64":
		name = "amd64"
	case "aarch64", "aarch_64":
		name = "arm64"
	}
	return name == arch()
}

func arch() string {
	if runtime.GOARCH == "386" {
		return "x86"
	}
	return runtime.GOARCH
}

// argument is one or more words of the command line, perhaps with rules.
type argument struct {
	Rules []rule
	Value []string
}

func (a *argument) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		a.Value = []string{one}
		return nil
	}
	var v struct {
		Rules []rule          `json:"rules"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	a.Rules = v.Rules
	if json.Unmarshal(v.Value, &one) == nil {
		a.Value = []string{one}
		return nil
	}
	return json.Unmarshal(v.Value, &a.Value)
}

func (a argument) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"rules": a.Rules, "value": a.Value})
}

// library is a jar the game needs. Mojang gives full addresses, mod loaders
// often only the name and a Maven repository.
type library struct {
	Name      string            `json:"name"`
	URL       string            `json:"url,omitempty"`
	SHA1      string            `json:"sha1,omitempty"`
	Size      int64             `json:"size,omitempty"`
	Rules     []rule            `json:"rules,omitempty"`
	Natives   map[string]string `json:"natives,omitempty"`
	Downloads *downloads        `json:"downloads,omitempty"`
	ClientReq *bool             `json:"clientreq,omitempty"` // in old versions of Forge
}

type downloads struct {
	Artifact    *remote           `json:"artifact,omitempty"`
	Classifiers map[string]remote `json:"classifiers,omitempty"`
}

const mojangLibraries = "https://libraries.minecraft.net/"

// mavenPath turns a name such as group:artifact:version:classifier@extension
// into the path of its file.
func mavenPath(name string) (string, error) {
	name, ext, ok := strings.Cut(name, "@")
	if !ok {
		ext = "jar"
	}
	parts := strings.Split(name, ":")
	if len(parts) < 3 || len(parts) > 4 {
		return "", fmt.Errorf(lang.T("%q is not the name of a library"), name)
	}
	base := parts[1] + "-" + strings.Join(parts[2:], "-") + "." + ext
	p := path.Join(strings.ReplaceAll(parts[0], ".", "/"), parts[1], parts[2], base)
	if !filepath.IsLocal(filepath.FromSlash(p)) {
		return "", errBroken
	}
	return p, nil
}

// key is what stays the same between versions of a library.
func (l library) key() string {
	parts := strings.Split(l.Name, ":")
	if len(parts) < 3 {
		return l.Name
	}
	return strings.Join(slices.Delete(parts, 2, 3), ":")
}

type libraryFile struct {
	file
	natives bool // to unpack, rather than to put on the class path
}

func (l library) files(d core.Dir) ([]libraryFile, error) {
	if !allowed(l.Rules, nil) || l.ClientReq != nil && !*l.ClientReq {
		return nil, nil
	}
	var list []libraryFile
	add := func(r remote, name string, natives bool) (err error) {
		if r.Path == "" { // Cleanroom leaves some out
			if r.Path, err = mavenPath(name); err != nil {
				return err
			}
		}
		local := filepath.FromSlash(r.Path)
		if !filepath.IsLocal(local) {
			return errBroken
		}
		list = append(list, libraryFile{file{filepath.Join(libraries(d), local), r.URL, r.SHA1, r.Size, false}, natives})
		return nil
	}
	if classifier := strings.ReplaceAll(l.Natives[system()], "${arch}", strconv.Itoa(strconv.IntSize)); classifier != "" && l.Downloads != nil {
		if r, ok := l.Downloads.Classifiers[classifier]; ok {
			if err := add(r, l.Name+":"+classifier, true); err != nil {
				return nil, err
			}
		}
	}
	switch {
	case l.Downloads != nil && l.Downloads.Artifact != nil:
		return list, add(*l.Downloads.Artifact, l.Name, false)
	case l.Downloads == nil && l.Natives == nil:
		p, err := mavenPath(l.Name)
		if err != nil {
			return nil, err
		}
		base := l.URL
		if base == "" {
			base = mojangLibraries
		}
		return list, add(remote{p, strings.TrimSuffix(base, "/") + "/" + p, l.SHA1, l.Size}, l.Name, false)
	}
	return list, nil
}

// with puts a mod loader on top of a version. Its libraries replace others of
// the same name.
func (v version) with(loader version) version {
	replaced, natives := map[string]bool{}, map[string]bool{}
	for _, l := range loader.Libraries {
		replaced[l.key()] = true
		if l.Natives[system()] != "" {
			natives[l.key()] = true
		}
	}
	// Fabric's loader does not start if a second copy of ASM is there.
	replaced["org.ow2.asm:asm-all"] = replaced["org.ow2.asm:asm"]
	all := slices.Clone(loader.Libraries)
	if loader.Whole {
		v.Libraries, v.Java = nil, loader.Java
	}
	for _, l := range v.Libraries {
		if !replaced[l.key()] && l.Natives == nil || l.Natives != nil && !natives[l.key()] {
			all = append(all, l)
		}
	}
	v.Libraries = all
	v.MainClass = loader.MainClass
	v.Arguments.Game = slices.Concat(v.Arguments.Game, loader.Arguments.Game)
	v.Arguments.JVM = slices.Concat(v.Arguments.JVM, loader.Arguments.JVM)
	if loader.OldArguments != "" {
		v.OldArguments = loader.OldArguments
	}
	return v
}

// vanilla returns Mojang's description of a version, from disk if it was used
// before.
func vanilla(ctx context.Context, d core.Dir, id string) (version, error) {
	var v version
	if !filepath.IsLocal(id) || filepath.Base(id) != id {
		return v, fmt.Errorf(lang.T("invalid Minecraft version %q"), id)
	}
	path := filepath.Join(versions(d), id, id+".json")
	if err := core.ReadJSON(path, &v); err == nil && v.ID == id && !repairs(ctx) {
		return v, nil
	}
	m, err := mojang.FetchManifest(ctx)
	if err != nil {
		return v, err
	}
	i := slices.IndexFunc(m.Versions, func(v mojang.Version) bool { return v.ID == id })
	if i < 0 {
		return v, fmt.Errorf(lang.T("Mojang has no Minecraft version %q"), id)
	}
	if err := web.Save(ctx, m.Versions[i].URL, path, m.Versions[i].SHA1, func(int64) {}); err != nil {
		return v, err
	}
	v = version{}
	if err := core.ReadJSON(path, &v); err != nil {
		os.Remove(path)
		return v, err
	}
	if v.ID != id || v.Downloads.Client.URL == "" || v.MainClass == "" {
		return v, errBroken
	}
	return v, nil
}

// getAssets downloads sounds, languages and the like. It returns the folder
// that very old versions want to find them in.
func getAssets(ctx context.Context, d core.Dir, v version, game string, p *Progress) (string, error) {
	id := v.AssetIndex.ID
	if id == "" || !filepath.IsLocal(id) {
		return "", errBroken
	}
	index := filepath.Join(assets(d), "indexes", id+".json")
	if err := fetch(ctx, p, lang.T("Downloading sounds and languages"), []file{{index, v.AssetIndex.URL, v.AssetIndex.SHA1, v.AssetIndex.Size, false}}); err != nil {
		return "", err
	}
	var list struct {
		Virtual   bool `json:"virtual"`
		Resources bool `json:"map_to_resources"`
		Objects   map[string]struct {
			Hash string `json:"hash"`
			Size int64  `json:"size"`
		} `json:"objects"`
	}
	if err := core.ReadJSON(index, &list); err != nil {
		return "", err
	}
	object := func(hash string) string { return filepath.Join(assets(d), "objects", hash[:2], hash) }
	files := make([]file, 0, len(list.Objects))
	for _, o := range list.Objects {
		if len(o.Hash) != 40 || !filepath.IsLocal(o.Hash) {
			return "", errBroken
		}
		files = append(files, file{object(o.Hash), "https://resources.download.minecraft.net/" + o.Hash[:2] + "/" + o.Hash, o.Hash, o.Size, false})
	}
	if err := fetch(ctx, p, lang.T("Downloading sounds and languages"), files); err != nil {
		return "", err
	}
	folder := assets(d)
	switch {
	case list.Resources:
		folder = filepath.Join(game, "resources")
	case list.Virtual:
		folder = filepath.Join(assets(d), "virtual", id)
		if repairs(ctx) { // these are other names or copies of the same files
			if err := os.RemoveAll(folder); err != nil {
				return "", err
			}
		}
	default:
		return folder, nil
	}
	for name, o := range list.Objects {
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return "", errBroken
		}
		if err := link(object(o.Hash), filepath.Join(folder, filepath.FromSlash(name))); err != nil {
			return "", err
		}
	}
	return folder, nil
}
