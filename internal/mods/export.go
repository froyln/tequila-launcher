package mods

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// packKeys name the mod loaders in packs of Modrinth's kind. It has no names
// for the others.
var packKeys = map[core.Loader]string{core.Fabric: "fabric-loader", core.Quilt: "quilt-loader", core.Forge: "forge", core.NeoForge: "neoforge"}

// CanExport reports whether a modpack can say which loader it needs.
func CanExport(l core.Loader) bool { return l == core.Vanilla || packKeys[l] != "" }

// Part is a file or folder right in the game folder of an instance.
type Part struct {
	Name   string
	Folder bool
	Files  int
	Bytes  int64
}

// shared are the parts that make a modpack. The others may be personal.
var shared = []string{"mods", "resourcepacks", "shaderpacks", "datapacks", "config", "defaultconfigs", "kubejs", "scripts"}

// Shared reports whether the part usually belongs in a modpack.
func (p Part) Shared() bool { return slices.Contains(shared, p.Name) }

// Parts lists what is in the game folder, with what usually goes into a modpack
// first. Empty folders are left out.
func Parts(d core.Dir, id string) ([]Part, error) {
	entries, err := os.ReadDir(d.GameDir(id))
	if err != nil {
		return nil, err
	}
	var list []Part
	for _, e := range entries {
		p := Part{Name: e.Name(), Folder: e.IsDir()}
		err := walk(d.GameDir(id), e.Name(), func(_ string, info fs.FileInfo) error {
			p.Files++
			p.Bytes += info.Size()
			return nil
		})
		if err != nil {
			return nil, err
		}
		if p.Files > 0 {
			list = append(list, p)
		}
	}
	rank := func(p Part) int { return (slices.Index(shared, p.Name) + len(shared) + 1) % (len(shared) + 1) }
	slices.SortStableFunc(list, func(a, b Part) int { return cmp.Compare(rank(a), rank(b)) })
	return list, nil
}

// walk visits the files of a part. Their names begin at the game folder and
// have slashes. Links are left out, as they lead to somewhere else.
func walk(game, part string, do func(name string, info fs.FileInfo) error) error {
	return filepath.WalkDir(filepath.Join(game, part), func(at string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(game, at)
		if err != nil {
			return err
		}
		return do(filepath.ToSlash(rel), info)
	})
}

// Export is what to make a modpack from.
type Export struct {
	Instance      core.Instance
	LoaderVersion string // without the version of the game
	Name, Version string
	Parts         []string // names of files and folders in the game folder
}

// exported is a file for a modpack.
type exported struct {
	name string
	size int64
	link *content.File // where to download it, or else it goes into the pack
}

type packIndex struct {
	Format       int               `json:"formatVersion"`
	Game         string            `json:"game"`
	Version      string            `json:"versionId"`
	Name         string            `json:"name"`
	Files        []packIndexFile   `json:"files"`
	Dependencies map[string]string `json:"dependencies"`
}

type packIndexFile struct {
	Path      string            `json:"path"`
	Hashes    map[string]string `json:"hashes"`
	Downloads []string          `json:"downloads"`
	Size      int64             `json:"fileSize"`
}

// ExportPack writes an instance to out as a modpack of Modrinth's kind. Mods and
// packs that the site knows become links, and all other files go inside. It
// returns the names of the mods and packs among those.
func ExportPack(ctx context.Context, d core.Dir, site Describer, e Export, out *os.File, j *Job) (inside []string, err error) {
	if !CanExport(e.Instance.Loader) {
		return nil, fmt.Errorf(lang.T("modpacks cannot say that they need %s"), e.Instance.Loader)
	}
	defer claim(d, e.Instance.ID)()
	game := d.GameDir(e.Instance.ID)
	self, err := out.Stat()
	if err != nil {
		return nil, err
	}
	var files []exported
	var total int64
	for _, part := range e.Parts {
		err := walk(game, part, func(name string, info fs.FileInfo) error {
			if os.SameFile(self, info) {
				return nil // the pack is being saved in the instance
			}
			if !allowed(name) {
				return fmt.Errorf(lang.T("%q has a name that does not work on Windows. Rename it, or leave out %s"), name, part)
			}
			files = append(files, exported{name: name, size: info.Size()})
			total += info.Size()
			return ctx.Err()
		})
		if err != nil {
			return nil, err
		}
	}
	j.Expect(total)
	if err := link(ctx, site, game, files); err != nil {
		return nil, err
	}

	index := packIndex{Format: 1, Game: "minecraft", Version: e.Version, Name: e.Name, Files: []packIndexFile{},
		Dependencies: map[string]string{"minecraft": e.Instance.GameVersion}}
	if key := packKeys[e.Instance.Loader]; key != "" {
		if e.LoaderVersion == "" {
			return nil, fmt.Errorf(lang.T("the version of %s is not known"), e.Instance.Loader)
		}
		index.Dependencies[key] = e.LoaderVersion
	}
	left := int64(maxUnpacked)
	for _, f := range files {
		if f.link != nil {
			index.Files = append(index.Files, packIndexFile{f.name, map[string]string{"sha1": f.link.SHA1, "sha512": f.link.SHA512}, []string{f.link.URL}, f.size})
			j.Add(f.size)
			continue
		}
		if left -= f.size; left < 0 {
			return nil, errors.New(lang.T("this would be more than 4 GB, which is too large for a modpack. Leave something out, such as worlds"))
		}
		if installable(f.name) {
			inside = append(inside, path.Base(f.name))
		}
	}
	z := zip.NewWriter(out)
	w, err := z.Create("modrinth.index.json")
	if err != nil {
		return nil, err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(index); err != nil {
		return nil, err
	}
	for _, f := range files {
		if f.link == nil {
			if err := pack(ctx, z, game, f.name, j); err != nil {
				return nil, err
			}
		}
	}
	return inside, z.Close()
}

// installable reports whether it is a mod or pack, which a site could know.
func installable(name string) bool {
	folder, _, _ := strings.Cut(name, "/")
	for kind, f := range folders {
		if kind != content.DataPack && folder == f[0] && usable(kind, strings.TrimSuffix(name, disabled)) {
			return true
		}
	}
	return false
}

// link finds out which files can be downloaded.
func link(ctx context.Context, site Describer, game string, files []exported) error {
	sums := make([]string, len(files))
	var ask []string
	for i, f := range files {
		if !installable(f.name) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		sum, err := hashFile(filepath.Join(game, filepath.FromSlash(f.name)))
		if err != nil {
			return err
		}
		sums[i], ask = sum, append(ask, sum)
	}
	if len(ask) == 0 {
		return nil
	}
	found, err := site.Lookup(ctx, ask)
	if err != nil {
		return err
	}
	for i, sum := range sums {
		file := found[sum].Version.File
		u, err := url.Parse(file.URL)
		// A version may have several files, and this has to be the same one.
		if sum == "" || err != nil || !strings.HasPrefix(file.URL, scheme) || !slices.Contains(packHosts, u.Host) || !strings.EqualFold(file.SHA1, sum) || len(file.SHA512) != 128 {
			continue
		}
		files[i].link = &file
	}
	return nil
}

// pack copies a file of the game folder into the archive.
func pack(ctx context.Context, z *zip.Writer, game, name string, j *Job) error {
	in, err := os.Open(filepath.Join(game, filepath.FromSlash(name)))
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	h := &zip.FileHeader{Name: "overrides/" + name, Method: zip.Deflate, Modified: info.ModTime()}
	switch strings.ToLower(filepath.Ext(strings.TrimSuffix(name, disabled))) {
	case ".jar", ".litemod", ".zip", ".png", ".mca", ".ogg", ".gz":
		h.Method = zip.Store // it is compressed already
	}
	w, err := z.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, &counted{ctx, in, j})
	return err
}

// counted reads until the work is cancelled, and counts what it read.
type counted struct {
	ctx context.Context
	r   io.Reader
	j   *Job
}

func (c *counted) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(p)
	c.j.Add(int64(n))
	return n, err
}

// PackFileName proposes a name for the file of a modpack that works on every
// system.
func PackFileName(name, version string) string {
	return cmp.Or(fileName(name+" "+version), "modpack") + ".mrpack"
}

// fileName leaves out what a name cannot have on every system.
func fileName(name string) string {
	return strings.Trim(plain(strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, name)), " .")
}
