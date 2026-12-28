// Package ftb is a client for the public list of Feed The Beast modpacks.
package ftb

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/web"
)

// Client talks to Feed The Beast. The zero value is ready to use.
type Client struct {
	// BaseURL replaces the API root, for tests.
	BaseURL string
}

var _ content.Source = Client{}

func (Client) Name() string          { return "FTB" }
func (Client) Filters() bool         { return false }
func (Client) Kinds() []content.Kind { return []content.Kind{content.Modpack} }
func (Client) Categories(context.Context, content.Kind) ([]content.Category, error) {
	return nil, nil
}

type pack struct {
	ID       int
	Name     string
	Slug     string
	Synopsis string
	Installs int
	Art      []struct{ URL, Type string }
	Authors  []struct{ Name string }
	Versions []struct {
		ID       int
		Name     string
		Type     string
		Released int64
		Updated  int64
		Private  bool
		Targets  []struct{ Name, Version, Type string }
	}
}

// Search finds modpacks by name, or lists the most installed ones. The site
// only names them, so the rest is fetched per pack. There is one page.
func (c Client) Search(ctx context.Context, q content.Query) (content.Result, error) {
	if q.Offset > 0 {
		return content.Result{Total: q.Offset}, nil
	}
	n := strconv.Itoa(max(q.Limit, 1))
	path := "/popular/installs/" + n
	if len(q.Text) > 2 { // the site refuses shorter searches
		path = "/search/" + n + "?term=" + url.QueryEscape(q.Text)
	}
	var found struct{ Packs []int }
	if err := c.get(ctx, path, &found); err != nil {
		return content.Result{}, err
	}
	hits := make([]content.Project, len(found.Packs))
	errs := make([]error, len(hits))
	slots := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, id := range found.Packs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			var p pack
			if errs[i] = c.get(ctx, "/"+strconv.Itoa(id), &p); errs[i] == nil {
				hits[i] = p.project()
			}
		})
	}
	wg.Wait()
	hits = slices.DeleteFunc(hits, func(p content.Project) bool { return p.Title == "" })
	if len(hits) == 0 && len(errs) > 0 {
		return content.Result{}, cmp.Or(errs...)
	}
	return content.Result{Hits: hits, Total: len(hits)}, nil
}

func (p *pack) project() content.Project {
	out := content.Project{ID: strconv.Itoa(p.ID), Title: p.Name, Description: p.Synopsis, Downloads: p.Installs,
		Page: "https://www.feed-the-beast.com/modpacks/" + strconv.Itoa(p.ID) + "-" + url.PathEscape(p.Slug)}
	if len(p.Authors) > 0 {
		out.Author = p.Authors[0].Name
	}
	for _, a := range p.Art {
		switch a.Type {
		case "square":
			out.Icon = a.URL
		case "splash":
			out.Banner = a.URL
		}
	}
	return out
}

// Project describes a single pack.
func (c Client) Project(ctx context.Context, id string) (content.Project, error) {
	var p pack
	err := c.get(ctx, "/"+url.PathEscape(id), &p)
	return p.project(), err
}

// Versions lists a pack's versions, newest first. The filters are ignored,
// since every version of a pack is for one game and loader.
func (c Client) Versions(ctx context.Context, project, _, _ string) ([]content.Version, error) {
	var p pack
	if err := c.get(ctx, "/"+url.PathEscape(project), &p); err != nil {
		return nil, err
	}
	var list []content.Version
	for _, v := range p.Versions {
		if v.Private {
			continue
		}
		out := content.Version{ID: strconv.Itoa(v.ID), Name: v.Name, Channel: v.Type, Published: time.Unix(cmp.Or(v.Released, v.Updated), 0)}
		for _, t := range v.Targets {
			switch t.Type {
			case "game":
				out.GameVersions = append(out.GameVersions, t.Version)
			case "modloader":
				out.Loaders = append(out.Loaders, t.Name)
			}
		}
		list = append(list, out)
	}
	slices.SortStableFunc(list, func(a, b content.Version) int { return b.Published.Compare(a.Published) })
	return list, nil
}

// Pack lists the files of a version. This site has no archives.
func (c Client) Pack(ctx context.Context, project, version string) (content.Pack, error) {
	var v struct {
		Targets []struct{ Name, Version, Type string }
		Specs   struct{ Recommended int }
		Files   []struct {
			Path, Name, URL, SHA1 string
			Size                  int64
			ServerOnly            bool
			CurseForge            struct{ Project json.RawMessage } // a number or a text
		}
	}
	if err := c.get(ctx, "/"+url.PathEscape(project)+"/"+url.PathEscape(version), &v); err != nil {
		return content.Pack{}, err
	}
	out := content.Pack{MemoryMB: v.Specs.Recommended}
	for _, t := range v.Targets {
		switch t.Type {
		case "game":
			out.GameVersion = t.Version
		case "modloader":
			out.Loader, out.LoaderVersion = t.Name, t.Version
		}
	}
	for _, f := range v.Files {
		if f.ServerOnly {
			continue
		}
		file := content.PackFile{Path: strings.TrimPrefix(strings.TrimSuffix(f.Path, "/")+"/"+f.Name, "./"),
			File: content.File{URL: f.URL, Name: f.Name, Size: f.Size, SHA1: f.SHA1}}
		if id := strings.Trim(string(f.CurseForge.Project), `"`); f.URL == "" && id != "" {
			file.Page = "https://www.curseforge.com/projects/" + url.PathEscape(id)
		}
		out.Files = append(out.Files, file)
	}
	return out, nil
}

func (c Client) get(ctx context.Context, path string, v any) error {
	return web.JSON(ctx, cmp.Or(c.BaseURL, "https://api.feed-the-beast.com/v1/modpacks/public/modpack")+path, v)
}
