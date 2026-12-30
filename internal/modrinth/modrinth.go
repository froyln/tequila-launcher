// Package modrinth is a client for the parts of the Modrinth API v2 that the
// launcher uses. See https://docs.modrinth.com.
package modrinth

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/web"
)

// Client talks to a Modrinth server. The zero value uses modrinth.com.
type Client struct {
	// BaseURL replaces the API root, for tests.
	BaseURL string
}

var _ content.Source = Client{}

func (Client) Name() string  { return "Modrinth" }
func (Client) Filters() bool { return true }
func (Client) Kinds() []content.Kind {
	return []content.Kind{content.Mod, content.Modpack, content.ResourcePack, content.Shader, content.DataPack}
}

// Categories lists the topics for one kind of project.
func (c Client) Categories(ctx context.Context, k content.Kind) ([]content.Category, error) {
	var all []struct {
		Name   string `json:"name"`
		Kind   string `json:"project_type"`
		Header string `json:"header"`
	}
	if err := c.get(ctx, "/tag/category", nil, &all); err != nil {
		return nil, err
	}
	if k == content.DataPack {
		k = content.Mod // they share their categories
	}
	var list []content.Category
	for _, a := range all {
		if a.Kind == string(k) {
			list = append(list, content.Category{ID: a.Name, Name: words(a.Name), Group: words(a.Header)})
		}
	}
	return list, nil
}

// words turns "game-mechanics" into "Game mechanics".
func words(s string) string {
	s = strings.ReplaceAll(s, "-", " ")
	if strings.HasSuffix(s, "x ") { // "8x-" means at most that
		return strings.TrimSpace(s) + " or less"
	}
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

var orders = map[content.Sort]string{
	content.Downloads: "downloads", content.Popularity: "follows",
	content.Updated: "updated", content.Newest: "newest",
}

// Search finds projects.
func (c Client) Search(ctx context.Context, q content.Query) (content.Result, error) {
	// Facets are an AND of ORs, written as nested JSON arrays.
	var facets [][]string
	add := func(key, value string) {
		if value != "" {
			facets = append(facets, []string{key + ":" + value})
		}
	}
	add("project_type", string(q.Kind))
	add("versions", q.GameVersion)
	add("categories", q.Loader) // the search index files loaders under categories
	for _, id := range q.Categories {
		add("categories", id)
	}

	p := url.Values{}
	if q.Text != "" {
		p.Set("query", q.Text)
	}
	if facets != nil {
		p.Set("facets", jsonText(facets))
	}
	if s := orders[q.Sort]; s != "" {
		p.Set("index", s)
	}
	if q.Offset > 0 {
		p.Set("offset", strconv.Itoa(q.Offset))
	}
	if q.Limit > 0 {
		p.Set("limit", strconv.Itoa(min(q.Limit, 100)))
	}
	var r struct {
		Hits []struct {
			ID          string   `json:"project_id"`
			Slug        string   `json:"slug"`
			Type        string   `json:"project_type"`
			Title       string   `json:"title"`
			Description string   `json:"description"`
			Author      string   `json:"author"`
			Icon        string   `json:"icon_url"`
			Downloads   int      `json:"downloads"`
			Gallery     []string `json:"gallery"`
			Featured    string   `json:"featured_gallery"`
			Color       uint32   `json:"color"`
		} `json:"hits"`
		Total int `json:"total_hits"`
	}
	if err := c.get(ctx, "/search", p, &r); err != nil {
		return content.Result{}, err
	}
	out := content.Result{Total: r.Total}
	for _, h := range r.Hits {
		if h.Featured == "" && len(h.Gallery) > 0 {
			h.Featured = h.Gallery[0]
		}
		out.Hits = append(out.Hits, content.Project{
			ID: h.ID, Title: h.Title, Description: h.Description, Author: h.Author,
			Page: "https://modrinth.com/" + url.PathEscape(cmp.Or(h.Type, "project")) + "/" + url.PathEscape(h.Slug),
			Icon: h.Icon, Banner: h.Featured, Downloads: h.Downloads, Color: h.Color,
		})
	}
	return out, nil
}

type project struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Type        string `json:"project_type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Icon        string `json:"icon_url"`
	Downloads   int    `json:"downloads"`
	Color       uint32 `json:"color"`
}

func (p project) content() content.Project {
	return content.Project{ID: p.ID, Title: p.Title, Description: p.Description, Icon: p.Icon, Downloads: p.Downloads, Color: p.Color,
		Page: "https://modrinth.com/" + url.PathEscape(cmp.Or(p.Type, "project")) + "/" + url.PathEscape(p.Slug)}
}

// Project describes a single project. The site leaves out the author here.
func (c Client) Project(ctx context.Context, id string) (content.Project, error) {
	var p project
	err := c.get(ctx, "/project/"+url.PathEscape(id), nil, &p)
	return p.content(), err
}

type file struct {
	URL     string `json:"url"`
	Name    string `json:"filename"`
	Primary bool   `json:"primary"`
	Size    int64  `json:"size"`
	Hashes  struct {
		SHA1   string `json:"sha1"`
		SHA512 string `json:"sha512"`
	} `json:"hashes"`
}

// Versions lists a project's versions, newest first. Empty filters match all.
func (c Client) Versions(ctx context.Context, project, gameVersion, loader string) ([]content.Version, error) {
	p := url.Values{"include_changelog": {"false"}}
	if gameVersion != "" {
		p.Set("game_versions", jsonText([]string{gameVersion}))
	}
	if loader != "" {
		p.Set("loaders", jsonText([]string{loader}))
	}
	var all []version
	if err := c.get(ctx, "/project/"+url.PathEscape(project)+"/version", p, &all); err != nil {
		return nil, err
	}
	list := make([]content.Version, len(all))
	for i, v := range all {
		list[i] = v.content()
	}
	return list, nil
}

type version struct {
	ID           string    `json:"id"`
	Project      string    `json:"project_id"`
	Name         string    `json:"name"`
	Channel      string    `json:"version_type"`
	Published    time.Time `json:"date_published"`
	GameVersions []string  `json:"game_versions"`
	Loaders      []string  `json:"loaders"`
	Files        []file    `json:"files"`
	Dependencies []struct {
		ProjectID string `json:"project_id"`
		VersionID string `json:"version_id"`
		Type      string `json:"dependency_type"`
	} `json:"dependencies"`
}

func (v version) content() content.Version {
	f := primary(v.Files)
	out := content.Version{
		ID: v.ID, Name: v.Name, Channel: v.Channel, Published: v.Published,
		GameVersions: v.GameVersions, Loaders: v.Loaders,
		File: content.File{URL: f.URL, Name: f.Name, Size: f.Size, SHA1: f.Hashes.SHA1, SHA512: f.Hashes.SHA512},
	}
	for _, d := range v.Dependencies {
		if d.Type == "required" || d.Type == "optional" {
			out.Dependencies = append(out.Dependencies, content.Dependency{
				ProjectID: d.ProjectID, VersionID: d.VersionID, Required: d.Type == "required"})
		}
	}
	return out
}

// Lookup describes many files at once, by their SHA-1. Those that the site does
// not know are left out. Addresses of files are no help, as old ones have the
// number of the version instead of its ID.
func (c Client) Lookup(ctx context.Context, hashes []string) (map[string]content.Found, error) {
	found, projects := map[string]content.Found{}, map[string]project{}
	question := struct {
		Hashes    []string `json:"hashes"`
		Algorithm string   `json:"algorithm"`
	}{Algorithm: "sha1"}
	for question.Hashes = range slices.Chunk(hashes, 100) { // so that the address below does not get too long
		var versions map[string]version
		if err := web.Ask(ctx, cmp.Or(c.BaseURL, root)+"/version_files", nil, question, &versions); err != nil {
			return nil, err
		}
		var need []string
		for _, v := range versions {
			if _, ok := projects[v.Project]; !ok && !slices.Contains(need, v.Project) {
				need = append(need, v.Project)
			}
		}
		if len(need) > 0 {
			var list []project
			if err := c.get(ctx, "/projects", url.Values{"ids": {jsonText(need)}}, &list); err != nil {
				return nil, err
			}
			for _, p := range list {
				projects[p.ID] = p
			}
		}
		for hash, v := range versions {
			if p, ok := projects[v.Project]; ok {
				found[hash] = content.Found{Kind: content.Kind(p.Type), Project: p.content(), Version: v.content()}
			}
		}
	}
	return found, nil
}

// Newest tells for many files at once, by their SHA-1, which version of the same
// project is the newest that fits. Files that the site does not know are left
// out. Of the project only the ID is there.
func (c Client) Newest(ctx context.Context, hashes []string, gameVersion string, loaders []string) (map[string]content.Found, error) {
	found := map[string]content.Found{}
	question := struct {
		Hashes    []string `json:"hashes"`
		Algorithm string   `json:"algorithm"`
		Games     []string `json:"game_versions"`
		Loaders   []string `json:"loaders,omitempty"`
	}{Algorithm: "sha1", Games: []string{gameVersion}, Loaders: loaders}
	for question.Hashes = range slices.Chunk(hashes, 100) {
		var versions map[string]version
		if err := web.Ask(ctx, cmp.Or(c.BaseURL, root)+"/version_files/update", nil, question, &versions); err != nil {
			return nil, err
		}
		for hash, v := range versions {
			found[hash] = content.Found{Project: content.Project{ID: v.Project}, Version: v.content()}
		}
	}
	return found, nil
}

// primary returns the file to install. Older versions mark none as primary,
// in which case Modrinth says to use the first.
func primary(files []file) file {
	for _, f := range files {
		if f.Primary {
			return f
		}
	}
	if len(files) > 0 {
		return files[0]
	}
	return file{}
}

const root = "https://api.modrinth.com/v2"

func (c Client) get(ctx context.Context, path string, p url.Values, v any) error {
	return web.JSON(ctx, cmp.Or(c.BaseURL, root)+path+"?"+p.Encode(), v)
}

func jsonText(v any) string {
	b, _ := json.Marshal(v) // only called with strings, which cannot fail
	return string(b)
}
