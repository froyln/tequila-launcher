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
	found, err := site.Lookup(ctx, hashes)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return []Item{}, nil // they still work, and are listed by their file names
	}
	for i := range items {
		if f, ok := found[hashes[i]]; ok {
			items[i].describe("Modrinth", f)
		}
	}
	return slices.DeleteFunc(items, func(i Item) bool { return i.Project == "" }), nil
}

func (i *Item) describe(site string, f content.Found) {
	i.Site, i.Project, i.Title, i.Icon, i.Color, i.Page = site, f.Project.ID, f.Project.Title, f.Project.Icon, f.Project.Color, f.Project.Page
	i.Version, i.VersionName, i.Published, i.Needs = f.Version.ID, f.Version.Name, f.Version.Published, needs(f.Version)
}
