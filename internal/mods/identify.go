package mods

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/froyln/tequila-launcher/internal/content"
)

// Identify asks Modrinth, by their hashes, what the files in a game folder are.
// Those it does not know are left out, and without an answer all are.
func Identify(ctx context.Context, site Describer, game string) ([]Item, error) {
	items, hashes := []Item{}, []string{}
	for _, kind := range Kinds {
		if kind == content.DataPack {
			continue // they are in worlds, and rarely many
		}
		folder := filepath.Join(game, folders[kind][0])
		files, err := os.ReadDir(folder)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		for _, f := range files {
			name := strings.TrimSuffix(f.Name(), disabled)
			if !f.Type().IsRegular() || !strings.EqualFold(filepath.Ext(name), folders[kind][1]) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			sum, err := hashFile(filepath.Join(folder, f.Name()))
			if err != nil {
				return nil, err
			}
			items, hashes = append(items, Item{Kind: kind, File: name}), append(hashes, sum)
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
