package mods

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// Missing is a file that the player has to download from a web page, as its
// author does not allow anything else.
type Missing struct {
	Title string `json:"title"`
	Path  string `json:"path"` // in the game folder, or empty if unknown
	Page  string `json:"page"`
	SHA1  string `json:"sha1,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Off   bool   `json:"off,omitempty"` // the player has to turn it on
}

// packRecord is what pack.json holds. The hashes tell later which files the
// player has changed.
type packRecord struct {
	Site        string            `json:"site"`
	Project     string            `json:"project"`
	Title       string            `json:"title"`
	Version     string            `json:"version"`
	VersionName string            `json:"versionName"`
	Files       map[string]string `json:"files"`              // SHA-1 by path
	Projects    map[string]string `json:"projects,omitempty"` // by path, if known
	Missing     []Missing         `json:"missing,omitempty"`
}

// StillMissing lists what an instance made from a modpack lacks.
func StillMissing(d core.Dir, id string) []Missing {
	var r packRecord
	if err := core.ReadJSON(d.PackFile(id), &r); err != nil {
		return nil // not made from a modpack
	}
	return slices.DeleteFunc(r.Missing, func(m Missing) bool {
		if m.Path == "" {
			return true // nobody could tell whether it is there
		}
		at := filepath.Join(d.GameDir(id), filepath.FromSlash(m.Path))
		_, on := os.Lstat(at)
		_, off := os.Lstat(at + disabled)
		return on == nil || off == nil
	})
}

type (
	// Describer is a site that can describe many files at once.
	Describer interface {
		// The keys are what the packs of the site name: hashes or file IDs.
		Lookup(ctx context.Context, keys []string) (map[string]content.Found, error)
	}
	// lister is a site whose packs are a list instead of an archive.
	lister interface {
		Pack(ctx context.Context, project, version string) (content.Pack, error)
	}
)

const (
	maxIndex    = 32 << 20
	maxUnpacked = 4 << 30
)

// packHosts are the only ones that packs from Modrinth may name.
var packHosts = []string{"cdn.modrinth.com", "github.com", "raw.githubusercontent.com", "gitlab.com"}

var errPack error = lang.Error("this modpack is damaged or of an unknown kind")

// openedPack is a version of a modpack that has been read and checked.
type openedPack struct {
	pack    content.Pack
	record  packRecord
	files   []content.PackFile // to download
	known   map[string]*content.Found
	total   int64 // bytes of the files
	archive *zip.Reader
	copied  []string // folders in the archive, to be copied into the game folder
	close   func()
}

// openPack reads what a version consists of and refuses it if it wants
// something that is not allowed.
func openPack(ctx context.Context, d core.Dir, src content.Source, p content.Project, v content.Version, j *Job) (_ *openedPack, err error) {
	o := &openedPack{close: func() {}}
	defer func() {
		if err != nil {
			o.close()
		}
	}()
	if l, ok := src.(lister); ok {
		if o.pack, err = l.Pack(ctx, p.ID, v.ID); err != nil {
			return nil, err
		}
	} else {
		if v.File.URL == "" && j.local(v.File) == "" {
			return nil, &WebOnly{src.Name(), []Missing{webOnly(src.Name(), p, v)}}
		}
		if v.File.URL != "" && !strings.HasPrefix(v.File.URL, scheme) {
			return nil, errPack
		}
		if err := os.MkdirAll(d.Instances(), 0o755); err != nil {
			return nil, err
		}
		tmp, err := os.MkdirTemp(d.Instances(), ".new-pack-")
		if err != nil {
			return nil, err
		}
		o.close = func() { os.RemoveAll(tmp) }
		j.total.Store(v.File.Size)
		if err := get(ctx, d, []download{{v.File, filepath.Join(tmp, "pack.zip"), true}}, j); err != nil {
			return nil, err
		}
		file, err := zip.OpenReader(filepath.Join(tmp, "pack.zip"))
		if err != nil {
			return nil, errPack
		}
		o.close = func() {
			file.Close()
			os.RemoveAll(tmp)
		}
		o.archive = &file.Reader
		names, ok := src.(Describer)
		if !ok {
			return nil, errPack
		}
		if o.pack, o.copied, err = readPack(ctx, o.archive, names); err != nil {
			return nil, err
		}
	}
	return o, o.check(src.Name(), p, v, j)
}

// check goes through the files that the pack wants, and refuses it if one is
// not allowed.
func (o *openedPack) check(site string, p content.Project, v content.Version, j *Job) error {
	o.known = map[string]*content.Found{}
	o.record = packRecord{Site: site, Project: p.ID, Title: p.Title, Version: v.ID, VersionName: v.Name,
		Files: map[string]string{}, Projects: map[string]string{}}
	for _, f := range o.pack.Files {
		if f.Path != "" && !allowed(f.Path) {
			return fmt.Errorf(lang.T("this modpack wants to write to %q, which is not allowed"), f.Path)
		}
		if f.File.URL == "" {
			title := path.Base(f.Path)
			if f.From != nil {
				title = f.From.Project.Title
			}
			if f.Path == "" { // nobody knows where it belongs
				o.record.Missing = append(o.record.Missing, Missing{Title: title, Page: f.Page})
				continue
			}
			o.record.Missing = append(o.record.Missing, Missing{title, f.Path, f.Page, strings.ToLower(f.File.SHA1), f.File.Size, f.Off})
			continue
		}
		if !strings.HasPrefix(f.File.URL, scheme) {
			return fmt.Errorf(lang.T("the address of %s is not safe"), path.Base(f.Path))
		}
		if _, twice := o.known[f.Path]; twice {
			continue
		}
		o.known[f.Path] = f.From
		o.record.Files[f.Path] = strings.ToLower(f.File.SHA1)
		if f.From != nil {
			o.record.Projects[f.Path] = f.From.Project.ID
		}
		o.files = append(o.files, f)
		o.total += f.File.Size
	}
	j.done.Store(0)
	j.total.Store(o.total)
	return nil
}

// setUp makes an instance run what the pack is for.
func (o *openedPack) setUp(in *core.Instance) {
	in.GameVersion, in.Loader, in.LoaderVersion = o.pack.GameVersion, core.Loader(o.pack.Loader), o.pack.LoaderVersion
	if in.Loader == "" {
		in.Loader = core.Vanilla
	}
	in.MemoryMB = max(in.MemoryMB, min(o.pack.MemoryMB, core.MemoryLimit()))
}

// unpack copies what is in the archive to a folder.
func (o *openedPack) unpack(ctx context.Context, d core.Dir, to string) error {
	left := int64(maxUnpacked)
	for _, folder := range o.copied {
		if err := unpack(ctx, d, o.archive, folder, to, o.record.Files, &left); err != nil {
			return err
		}
	}
	return nil
}

// InstallPack makes a new instance from a version of a modpack. It also returns
// what the player has to get themselves. If anything else fails, nothing stays.
func InstallPack(ctx context.Context, d core.Dir, src content.Source, p content.Project, v content.Version, memoryMB int, j *Job) (core.Instance, []Missing, error) {
	o, err := openPack(ctx, d, src, p, v, j)
	if err != nil {
		return core.Instance{}, nil, err
	}
	defer o.close()
	return o.install(ctx, d, memoryMB, j)
}

func (o *openedPack) install(ctx context.Context, d core.Dir, memoryMB int, j *Job) (core.Instance, []Missing, error) {
	in := core.Instance{Name: o.record.Title, MemoryMB: memoryMB}
	o.setUp(&in)
	in, err := d.BuildInstance(in, func(game string) error {
		if err := os.MkdirAll(filepath.Join(game, "mods"), 0o755); err != nil {
			return err
		}
		var list []download
		for _, f := range o.files {
			to := filepath.Join(game, filepath.FromSlash(f.Path))
			if f.Off {
				to += disabled
			}
			list = append(list, download{f.File, to, !installable(f.Path)})
		}
		if err := get(ctx, d, list, j); err != nil {
			return err
		}
		if err := o.fillHashes(list); err != nil {
			return err
		}
		if err := o.unpack(ctx, d, game); err != nil {
			return err
		}
		if err := core.WriteJSON(filepath.Join(filepath.Dir(game), "content.json"), packItems(o.record.Site, o.record.Files, o.known)); err != nil {
			return err
		}
		return core.WriteJSON(filepath.Join(filepath.Dir(game), "pack.json"), o.record)
	})
	if err != nil {
		return core.Instance{}, nil, err
	}
	return in, o.record.Missing, nil
}

// fillHashes adds the hashes that the site did not give. The list has the
// downloads of o.files in the same order.
func (o *openedPack) fillHashes(list []download) error {
	for i, f := range o.files {
		if o.record.Files[f.Path] == "" {
			sum, err := hashFile(list[i].to)
			if err != nil {
				return err
			}
			o.record.Files[f.Path] = sum
		}
	}
	return nil
}

func hashFile(name string) (string, error) { return core.HashFile(context.Background(), name) }

// packItems describes the mods and packs among the files of a modpack.
func packItems(site string, files map[string]string, known map[string]*content.Found) []Item {
	items := []Item{}
	for name := range files {
		file := strings.TrimSuffix(path.Base(name), disabled)
		for kind, f := range folders {
			if kind == content.DataPack || path.Dir(name) != f[0] || !usable(kind, file) {
				continue
			}
			it := Item{Kind: kind, File: file, Pack: true}
			if k := known[name]; k != nil {
				it.describe(site, *k)
			}
			items = append(items, it)
		}
	}
	slices.SortFunc(items, func(a, b Item) int { return strings.Compare(a.File, b.File) })
	return items
}

// allowed makes sure that a path stays in the game folder on every system.
func allowed(name string) bool {
	return name != "" && path.Clean(name) == name && name != "." && !strings.ContainsAny(name, `\:`) && filepath.IsLocal(filepath.FromSlash(name))
}

// unpack copies a folder of the archive into the game folder.
func unpack(ctx context.Context, d core.Dir, z *zip.Reader, folder, game string, hashes map[string]string, left *int64) error {
	for _, f := range z.File {
		name, ok := strings.CutPrefix(f.Name, folder+"/")
		if !ok || name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		if !allowed(name) || !f.Mode().IsRegular() {
			return fmt.Errorf(lang.T("this modpack wants to write to %q, which is not allowed"), name)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		to := filepath.Join(game, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		sum, err := extract(f, to, left)
		if err != nil {
			return err
		}
		hashes[name] = sum
		if installable(name) {
			_, _ = d.Share(ctx, to, sum) // only saves space
		}
	}
	return nil
}

func extract(f *zip.File, to string, left *int64) (sum string, err error) {
	from, err := f.Open()
	if err != nil {
		return "", errPack
	}
	defer from.Close()
	// The pack may have had it downloaded, too. That one can belong to other
	// instances as well, so it is not written to.
	if err := os.Remove(to); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	hash := sha1.New()
	n, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(from, *left+1))
	if err := errors.Join(err, out.Close()); err != nil {
		return "", fmt.Errorf(lang.T("%s cannot be unpacked: %w"), path.Base(f.Name), err)
	}
	if *left -= n; *left < 0 {
		return "", errors.New(lang.T("this modpack is too large"))
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// readPack finds out what kind of archive it is and reads its index. Without a
// Describer it only reads what does not need the network.
func readPack(ctx context.Context, z *zip.Reader, d Describer) (content.Pack, []string, error) {
	if f, err := z.Open("modrinth.index.json"); err == nil {
		defer f.Close()
		p, err := readModrinth(ctx, f, d)
		return p, []string{"overrides", "client-overrides"}, err
	}
	if f, err := z.Open("manifest.json"); err == nil {
		defer f.Close()
		return readCurseForge(ctx, f, d)
	}
	return content.Pack{}, nil, errPack
}

func readModrinth(ctx context.Context, r io.Reader, d Describer) (content.Pack, error) {
	var index struct {
		Format  int    `json:"formatVersion"`
		Game    string `json:"game"`
		Name    string `json:"name"`
		Version string `json:"versionId"`
		Files   []struct {
			Path   string `json:"path"`
			Hashes struct {
				SHA1 string `json:"sha1"`
			} `json:"hashes"`
			Env       map[string]string `json:"env"`
			Downloads []string          `json:"downloads"`
			Size      int64             `json:"fileSize"`
		} `json:"files"`
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.NewDecoder(io.LimitReader(r, maxIndex)).Decode(&index); err != nil || index.Format != 1 || index.Game != "minecraft" {
		return content.Pack{}, errPack
	}
	p := content.Pack{Name: index.Name, Version: index.Version, GameVersion: index.Dependencies["minecraft"]}
	if p.GameVersion == "" {
		return p, errPack
	}
	for key, loader := range map[string]core.Loader{"fabric-loader": core.Fabric, "quilt-loader": core.Quilt, "forge": core.Forge, "neoforge": core.NeoForge} {
		if v := index.Dependencies[key]; v != "" {
			p.Loader, p.LoaderVersion = string(loader), v
		}
	}
	var hashes []string
	for _, f := range index.Files {
		if f.Env["client"] == "unsupported" {
			continue
		}
		file := content.PackFile{Path: f.Path, File: content.File{Name: path.Base(f.Path), Size: f.Size, SHA1: strings.ToLower(f.Hashes.SHA1)}}
		for _, address := range f.Downloads {
			if u, err := url.Parse(address); err == nil && slices.Contains(packHosts, u.Host) {
				file.File.URL = address
				break
			}
		}
		if file.File.URL == "" || len(file.File.SHA1) != 40 {
			return p, fmt.Errorf(lang.T("%s has no address that is allowed"), path.Base(f.Path))
		}
		p.Files = append(p.Files, file)
		hashes = append(hashes, file.File.SHA1)
	}
	if d != nil && len(hashes) > 0 {
		found, err := d.Lookup(ctx, hashes)
		if ctx.Err() != nil {
			return p, ctx.Err()
		}
		if err == nil { // it is only about titles and pictures
			for i, hash := range hashes {
				if f, ok := found[hash]; ok {
					p.Files[i].From = &f
				}
			}
		}
	}
	return p, nil
}

func readCurseForge(ctx context.Context, r io.Reader, d Describer) (content.Pack, []string, error) {
	var m struct {
		Minecraft struct {
			Version string
			Loaders []struct {
				ID      string
				Primary bool
			} `json:"modLoaders"`
			Memory int `json:"recommendedRam"`
		}
		Files []struct {
			Project  int `json:"projectID"`
			File     int `json:"fileID"`
			Required *bool
		}
		Name, Version, Overrides string
	}
	if err := json.NewDecoder(io.LimitReader(r, maxIndex)).Decode(&m); err != nil || m.Minecraft.Version == "" {
		return content.Pack{}, nil, errPack
	}
	p := content.Pack{Name: m.Name, Version: m.Version, GameVersion: m.Minecraft.Version, MemoryMB: m.Minecraft.Memory}
	for i, l := range m.Minecraft.Loaders {
		if i == 0 || l.Primary {
			p.Loader, p.LoaderVersion, _ = strings.Cut(l.ID, "-")
		}
	}
	if d == nil {
		return p, nil, nil
	}
	ids := make([]string, len(m.Files))
	for i, f := range m.Files {
		ids[i] = strconv.Itoa(f.File)
	}
	found := map[string]content.Found{}
	if len(ids) > 0 {
		var err error
		if found, err = d.Lookup(ctx, ids); err != nil {
			return p, nil, err
		}
	}
	for i, f := range m.Files {
		v, ok := found[ids[i]]
		if !ok {
			page := "https://www.curseforge.com/projects/" + strconv.Itoa(f.Project)
			p.Files = append(p.Files, content.PackFile{Page: page, From: &content.Found{Project: content.Project{Title: lang.T("A file that is gone (project %s)", strconv.Itoa(f.Project))}}})
			continue
		}
		file := content.PackFile{Path: "mods/" + v.Version.File.Name, File: v.Version.File, From: &v, Off: f.Required != nil && !*f.Required}
		if v.Project.Page != "" {
			file.Page = v.Project.Page + "/files/" + ids[i]
		}
		switch dir, ok := folders[v.Kind]; {
		case ok:
			file.Path = dir[0] + "/" + v.Version.File.Name
		case !core.IsMod(v.Version.File.Name): // such as a world
			file.Path, file.File.URL = "", ""
		}
		p.Files = append(p.Files, file)
	}
	if m.Overrides == "" {
		m.Overrides = "overrides"
	}
	return p, []string{strings.TrimSuffix(m.Overrides, "/")}, nil
}
