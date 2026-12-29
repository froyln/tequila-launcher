package mods

import (
	"archive/zip"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// PackFile is a modpack that the player has as a file.
type PackFile struct {
	Title   string
	Site    string // that its files come from
	Pack    content.Pack
	path    string
	version string
}

// ReadPackFile tells what is in a file, without using the network.
func ReadPackFile(name string) (PackFile, error) {
	z, err := zip.OpenReader(name)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		return PackFile{}, err
	} else if err != nil {
		return PackFile{}, errPack
	}
	defer z.Close()
	p := PackFile{path: name}
	for _, f := range z.File {
		switch dir, base := path.Split(f.Name); {
		case f.Name == "modrinth.index.json":
			p.Site = "Modrinth"
		case f.Name == "manifest.json" && p.Site == "":
			p.Site = "CurseForge"
		case base == "mmc-pack.json" && strings.Count(dir, "/") < 2:
			return p, errors.New(lang.T("this is an instance from Prism Launcher or MultiMC. Export it there as a Modrinth or CurseForge pack, and choose that file"))
		}
	}
	if p.Pack, _, err = readPack(context.Background(), &z.Reader, nil); err != nil {
		return p, err
	}
	p.Title, p.version = plain(p.Pack.Name), plain(p.Pack.Version)
	if p.Title == "" {
		p.Title = plain(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)))
	}
	return p, nil
}

// plain makes a name from a file fit for one line.
func plain(s string) string {
	list := []rune(strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " "))
	return string(list[:min(len(list), 80)])
}

// InstallPackFile makes a new instance from a file, like InstallPack. If
// Modrinth knows the file, the instance can be updated later.
func InstallPackFile(ctx context.Context, d core.Dir, sources []content.Source, file PackFile, memoryMB int, j *Job) (core.Instance, []Missing, error) {
	at := slices.IndexFunc(sources, func(s content.Source) bool { return s.Name() == file.Site })
	if at < 0 {
		return core.Instance{}, nil, errPack
	}
	names, ok := sources[at].(Describer)
	if !ok {
		return core.Instance{}, nil, errPack
	}
	z, err := zip.OpenReader(file.path)
	if err != nil {
		return core.Instance{}, nil, fmt.Errorf(lang.T("the file cannot be read any more: %w"), err)
	}
	defer z.Close()
	o := &openedPack{archive: &z.Reader}
	if o.pack, o.copied, err = readPack(ctx, o.archive, names); err != nil {
		return core.Instance{}, nil, err
	}
	p, v := content.Project{Title: file.Title}, content.Version{Name: file.version}
	if file.Site == "Modrinth" { // CurseForge cannot be asked by hash
		sum, err := hashFile(file.path)
		if err != nil {
			return core.Instance{}, nil, err
		}
		// Without an answer, only updates are not possible.
		if found, err := names.Lookup(ctx, []string{sum}); err == nil && found[sum].Kind == content.Modpack {
			p, v = found[sum].Project, found[sum].Version
		}
	}
	v.Name = cmp.Or(v.Name, file.Title)
	if err := o.check(file.Site, p, v, j); err != nil {
		return core.Instance{}, nil, err
	}
	return o.install(ctx, d, memoryMB, j)
}
