package mods

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
)

// Identify asks Modrinth, by their hashes, what the files in the game folder of
// an instance are. Those it does not know are left out, and without an answer
// all are.
func Identify(ctx context.Context, site Describer, in core.Instance, game string) ([]Item, error) {
	items, hashes := []Item{}, []string{}
	look := func(kind content.Kind, below string) error {
		folder := filepath.Join(game, folders[kind][0], below)
		files, err := os.ReadDir(folder)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		for _, f := range files {
			name := strings.TrimSuffix(f.Name(), disabled)
			if !f.Type().IsRegular() || !usable(kind, name) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			sum, err := hashFile(filepath.Join(folder, f.Name()))
			if err != nil {
				return err
			}
			items, hashes = append(items, Item{Kind: kind, File: path.Join(below, name)}), append(hashes, sum)
		}
		return nil
	}
	for _, kind := range Kinds {
		below := []string{""}
		switch kind {
		case content.DataPack:
			continue // they are in worlds, and rarely many
		case content.Mod:
			below = in.ModFolders()
		}
		for _, folder := range below {
			if err := look(kind, folder); err != nil {
				return nil, err
			}
		}
	}
	if len(items) == 0 {
		return items, nil
	}
	items, err := recognized(ctx, site, "Modrinth", items, hashes)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return []Item{}, nil // they still work, and are listed by their file names
	}
	return items, nil
}

// recognized returns the items that a site knows by their hashes, described.
func recognized(ctx context.Context, site Describer, name string, items []Item, hashes []string) ([]Item, error) {
	found, err := site.Lookup(ctx, hashes)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if f, ok := found[hashes[i]]; ok {
			items[i].describe(name, f)
		}
	}
	return slices.DeleteFunc(items, func(i Item) bool { return i.Project == "" }), nil
}

// Recognize asks the sites that know files by their hashes what the user has
// added by hand, and writes it down, so that it can be updated. It returns the
// new list, also next to an error of a site. Files that the user had to fetch
// for a modpack are left out, as they belong to it.
func Recognize(ctx context.Context, d core.Dir, sources []content.Source, in core.Instance) ([]Item, error) {
	list, err := List(d, in.ID)
	if err != nil {
		return nil, err
	}
	var pack packRecord
	_ = core.ReadJSON(d.PackFile(in.ID), &pack) // most have none
	var items []Item
	var hashes []string
	for _, i := range list {
		if !i.ByHand() || slices.ContainsFunc(pack.Missing, func(m Missing) bool { return m.Path == i.folder()+"/"+i.File }) {
			continue
		}
		if sum, err := core.HashFile(ctx, i.path(d, in.ID)); err == nil { // or it is gone by now
			items, hashes = append(items, i), append(hashes, sum)
		}
	}
	if len(items) == 0 {
		return list, ctx.Err()
	}
	var errs []error
	var known []Item
	for _, s := range sources {
		site, ok := s.(Describer)
		if _, byHash := s.(Bulk); !ok || !byHash { // CurseForge looks files up by their IDs
			continue
		}
		found, err := recognized(ctx, site, s.Name(), slices.Clone(items), hashes)
		known, errs = append(known, found...), append(errs, err)
	}
	if len(known) == 0 {
		return list, errors.Join(errs...)
	}

	// The sites may have taken a while, so look again.
	defer claim(d, in.ID)()
	if list, err = List(d, in.ID); err != nil {
		return nil, err
	}
	for n, i := range list {
		at := slices.IndexFunc(known, func(k Item) bool { return k.Kind == i.Kind && k.File == i.File })
		if at >= 0 && i.ByHand() {
			list[n] = known[at]
			list[n].Off = i.Off
		}
	}
	return list, errors.Join(append(errs, save(d, in.ID, list))...)
}

func (i *Item) describe(site string, f content.Found) {
	i.Site, i.Project, i.Title, i.Icon, i.Color, i.Page = site, f.Project.ID, f.Project.Title, f.Project.Icon, f.Project.Color, f.Project.Page
	i.Version, i.VersionName, i.Published, i.Needs = f.Version.ID, f.Version.Name, f.Version.Published, needs(f.Version)
}
