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
)

// Missing is a file that the player has to download from a web page, as its
// author does not allow anything else.
type Missing struct {
	Title string `json:"title"`
	Path  string `json:"path"` // in the game folder, or empty if unknown
	Page  string `json:"page"`
}

// packRecord is what pack.json holds. The hashes tell later which files the
// player has changed.
type packRecord struct {
	Site        string            `json:"site"`
	Project     string            `json:"project"`
	Title       string            `json:"title"`
	Version     string            `json:"version"`
	VersionName string            `json:"versionName"`
	Files       map[string]string `json:"files"` // SHA-1 by path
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

// Sites that can describe many versions at once, and those whose packs are a
// list instead of an archive.
type (
	describer interface {
		Lookup(ctx context.Context, versions []string) (map[string]content.Found, error)
	}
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

var errPack = errors.New("this modpack is damaged or of an unknown kind")

// InstallPack makes a new instance from a version of a modpack. It also returns
// what the player has to get themselves. If anything else fails, nothing stays.
func InstallPack(ctx context.Context, d core.Dir, src content.Source, p content.Project, v content.Version, memoryMB int, j *Job) (core.Instance, []Missing, error) {
	fail := func(err error) (core.Instance, []Missing, error) { return core.Instance{}, nil, err }
	var pack content.Pack
	var archive *zip.Reader
	var copied []string // folders in the archive, to be copied into the game folder
	if l, ok := src.(lister); ok {
		var err error
		if pack, err = l.Pack(ctx, p.ID, v.ID); err != nil {
			return fail(err)
		}
	} else {
		if v.File.URL == "" {
			return fail(&WebOnly{Title: p.Title, Site: src.Name(), Page: p.Page})
		}
		if !strings.HasPrefix(v.File.URL, scheme) {
			return fail(errPack)
		}
		if err := os.MkdirAll(d.Instances(), 0o755); err != nil {
			return fail(err)
		}
		tmp, err := os.MkdirTemp(d.Instances(), ".new-pack-")
		if err != nil {
			return fail(err)
		}
		defer os.RemoveAll(tmp)
		j.total.Store(v.File.Size)
		if err := get(ctx, []download{{v.File, filepath.Join(tmp, "pack.zip")}}, j); err != nil {
			return fail(err)
		}
		file, err := zip.OpenReader(filepath.Join(tmp, "pack.zip"))
		if err != nil {
			return fail(errPack)
		}
		defer file.Close()
		archive = &file.Reader
		if pack, copied, err = readPack(ctx, archive, src); err != nil {
			return fail(err)
		}
	}

	in := core.Instance{Name: p.Title, GameVersion: pack.GameVersion, Loader: core.Loader(pack.Loader), LoaderVersion: pack.LoaderVersion,
		MemoryMB: max(memoryMB, min(pack.MemoryMB, core.MemoryLimit()))}
	if in.Loader == "" {
		in.Loader = core.Vanilla
	}
	record := packRecord{Site: src.Name(), Project: p.ID, Title: p.Title, Version: v.ID, VersionName: v.Name, Files: map[string]string{}}
	known := map[string]*content.Found{}
	var files []content.PackFile
	var total int64
	for _, f := range pack.Files {
		if f.Path != "" && !allowed(f.Path) {
			return fail(fmt.Errorf("this modpack wants to write to %q, which is not allowed", f.Path))
		}
		if f.File.URL == "" {
			title := path.Base(f.Path)
			if f.From != nil {
				title = f.From.Project.Title
			}
			record.Missing = append(record.Missing, Missing{Title: title, Path: f.Path, Page: f.Page})
			continue
		}
		if !strings.HasPrefix(f.File.URL, scheme) {
			return fail(fmt.Errorf("the address of %s is not safe", path.Base(f.Path)))
		}
		if _, twice := known[f.Path]; twice {
			continue
		}
		known[f.Path] = f.From
		record.Files[f.Path] = strings.ToLower(f.File.SHA1)
		files = append(files, f)
		total += f.File.Size
	}
	j.done.Store(0)
	j.total.Store(total)

	in, err := d.BuildInstance(in, func(game string) error {
		if err := os.MkdirAll(filepath.Join(game, "mods"), 0o755); err != nil {
			return err
		}
		var list []download
		for _, f := range files {
			to := filepath.Join(game, filepath.FromSlash(f.Path))
			if f.Off {
				to += disabled
			}
			list = append(list, download{f.File, to})
		}
		if err := get(ctx, list, j); err != nil {
			return err
		}
		left := int64(maxUnpacked)
		for _, folder := range copied {
			if err := unpack(ctx, archive, folder, game, record.Files, &left); err != nil {
				return err
			}
		}
		if err := core.WriteJSON(filepath.Join(filepath.Dir(game), "content.json"), packItems(src.Name(), record.Files, known)); err != nil {
			return err
		}
		return core.WriteJSON(filepath.Join(filepath.Dir(game), "pack.json"), record)
	})
	if err != nil {
		return fail(err)
	}
	return in, record.Missing, nil
}

// packItems describes the mods and packs among the files of a modpack.
func packItems(site string, files map[string]string, known map[string]*content.Found) []Item {
	items := []Item{}
	for name := range files {
		file := strings.TrimSuffix(path.Base(name), disabled)
		for kind, f := range folders {
			if path.Dir(name) != f[0] || !strings.EqualFold(path.Ext(file), f[1]) {
				continue
			}
			it := Item{Kind: kind, File: file, Pack: true}
			if k := known[name]; k != nil {
				it.Site, it.Project, it.Title, it.Icon, it.Color, it.Page = site, k.Project.ID, k.Project.Title, k.Project.Icon, k.Project.Color, k.Project.Page
				it.Version, it.VersionName, it.Published = k.Version.ID, k.Version.Name, k.Version.Published
				it.Needs = needs(k.Version)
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
func unpack(ctx context.Context, z *zip.Reader, folder, game string, hashes map[string]string, left *int64) error {
	for _, f := range z.File {
		name, ok := strings.CutPrefix(f.Name, folder+"/")
		if !ok || name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		if !allowed(name) || !f.Mode().IsRegular() {
			return fmt.Errorf("this modpack wants to write to %q, which is not allowed", name)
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
	}
	return nil
}

func extract(f *zip.File, to string, left *int64) (sum string, err error) {
	from, err := f.Open()
	if err != nil {
		return "", errPack
	}
	defer from.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	hash := sha1.New()
	n, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(from, *left+1))
	if err := errors.Join(err, out.Close()); err != nil {
		return "", fmt.Errorf("%s cannot be unpacked: %w", path.Base(f.Name), err)
	}
	if *left -= n; *left < 0 {
		return "", errors.New("this modpack is too large")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// readPack finds out what kind of archive it is and reads its index.
func readPack(ctx context.Context, z *zip.Reader, src content.Source) (content.Pack, []string, error) {
	d, _ := src.(describer)
	if f, err := z.Open("modrinth.index.json"); err == nil {
		defer f.Close()
		p, err := readModrinth(ctx, f, d)
		return p, []string{"overrides", "client-overrides"}, err
	}
	if f, err := z.Open("manifest.json"); err == nil && d != nil {
		defer f.Close()
		return readCurseForge(ctx, f, d)
	}
	return content.Pack{}, nil, errPack
}

func readModrinth(ctx context.Context, r io.Reader, d describer) (content.Pack, error) {
	var index struct {
		Format int    `json:"formatVersion"`
		Game   string `json:"game"`
		Files  []struct {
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
	p := content.Pack{GameVersion: index.Dependencies["minecraft"]}
	for key, loader := range map[string]core.Loader{"fabric-loader": core.Fabric, "quilt-loader": core.Quilt, "forge": core.Forge, "neoforge": core.NeoForge} {
		if v := index.Dependencies[key]; v != "" {
			p.Loader, p.LoaderVersion = string(loader), v
		}
	}
	var ids []string
	at := map[string]int{} // of the file, by its version
	for _, f := range index.Files {
		if f.Env["client"] == "unsupported" {
			continue
		}
		file := content.PackFile{Path: f.Path, File: content.File{Name: path.Base(f.Path), Size: f.Size, SHA1: f.Hashes.SHA1}}
		for _, address := range f.Downloads {
			if u, err := url.Parse(address); err == nil && slices.Contains(packHosts, u.Host) {
				file.File.URL = address
				// The address names the project and the version.
				if parts := strings.Split(u.Path, "/"); len(parts) == 6 && parts[1] == "data" && parts[3] == "versions" {
					ids = append(ids, parts[4])
					at[parts[4]] = len(p.Files)
				}
				break
			}
		}
		if file.File.URL == "" || len(file.File.SHA1) != 40 {
			return p, fmt.Errorf("%s has no address that is allowed", path.Base(f.Path))
		}
		p.Files = append(p.Files, file)
	}
	if d != nil && len(ids) > 0 {
		found, err := d.Lookup(ctx, ids)
		if ctx.Err() != nil {
			return p, ctx.Err()
		}
		if err == nil { // it is only about titles and pictures
			for id, f := range found {
				p.Files[at[id]].From = &f
			}
		}
	}
	return p, nil
}

func readCurseForge(ctx context.Context, r io.Reader, d describer) (content.Pack, []string, error) {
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
		Overrides string
	}
	if err := json.NewDecoder(io.LimitReader(r, maxIndex)).Decode(&m); err != nil || m.Minecraft.Version == "" {
		return content.Pack{}, nil, errPack
	}
	p := content.Pack{GameVersion: m.Minecraft.Version, MemoryMB: m.Minecraft.Memory}
	for i, l := range m.Minecraft.Loaders {
		if i == 0 || l.Primary {
			p.Loader, p.LoaderVersion, _ = strings.Cut(l.ID, "-")
		}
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
			p.Files = append(p.Files, content.PackFile{Page: page, From: &content.Found{Project: content.Project{Title: "A file that is gone (project " + strconv.Itoa(f.Project) + ")"}}})
			continue
		}
		file := content.PackFile{Path: "mods/" + v.Version.File.Name, File: v.Version.File, From: &v, Off: f.Required != nil && !*f.Required}
		if v.Project.Page != "" {
			file.Page = v.Project.Page + "/files/" + ids[i]
		}
		switch dir, ok := folders[v.Kind]; {
		case ok:
			file.Path = dir[0] + "/" + v.Version.File.Name
		case v.Kind == content.DataPack:
			file.Path = "datapacks/" + v.Version.File.Name
		case !strings.EqualFold(path.Ext(v.Version.File.Name), ".jar"): // such as a world
			file.Path, file.File.URL = "", ""
		}
		p.Files = append(p.Files, file)
	}
	if m.Overrides == "" {
		m.Overrides = "overrides"
	}
	return p, []string{strings.TrimSuffix(m.Overrides, "/")}, nil
}
