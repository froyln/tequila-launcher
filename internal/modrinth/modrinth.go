// Package modrinth is a client for the parts of the Modrinth API v2 that the
// launcher uses. See https://docs.modrinth.com.
package modrinth

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"

	"github.com/froyln/tequila-launcher/internal/web"
)

// Client talks to a Modrinth server. The zero value uses modrinth.com.
type Client struct {
	// BaseURL replaces the API root, for tests.
	BaseURL string
}

// ProjectType is a kind of project that can be searched for.
type ProjectType string

const (
	Mod     ProjectType = "mod"
	Modpack ProjectType = "modpack"
)

// Query describes a search. Empty fields do not filter.
type Query struct {
	Text        string
	Type        ProjectType
	GameVersion string
	Loader      string
	Offset      int
	Limit       int // at most 100; 0 means the server's default of 10
}

// Project is a search result.
type Project struct {
	ID          string   `json:"project_id"`
	Slug        string   `json:"slug"`
	Type        string   `json:"project_type"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	IconURL     string   `json:"icon_url"`
	Downloads   int      `json:"downloads"`
	Gallery     []string `json:"gallery"`
	Featured    string   `json:"featured_gallery"` // the author's favourite picture
	Color       uint32   `json:"color"`            // average colour of the icon, 0xRRGGBB
	Categories  []string `json:"display_categories"`
}

// SearchResult is one page of results.
type SearchResult struct {
	Hits  []Project `json:"hits"`
	Total int       `json:"total_hits"`
}

// Version is one published version of a project.
type Version struct {
	ID           string       `json:"id"`
	ProjectID    string       `json:"project_id"`
	Name         string       `json:"name"`
	Number       string       `json:"version_number"`
	Channel      string       `json:"version_type"` // release, beta or alpha
	Published    time.Time    `json:"date_published"`
	GameVersions []string     `json:"game_versions"`
	Loaders      []string     `json:"loaders"`
	Files        []File       `json:"files"`
	Dependencies []Dependency `json:"dependencies"`
}

// File is a download belonging to a version.
type File struct {
	URL     string `json:"url"`
	Name    string `json:"filename"`
	Primary bool   `json:"primary"`
	Size    int64  `json:"size"`
	Hashes  struct {
		SHA1   string `json:"sha1"`
		SHA512 string `json:"sha512"`
	} `json:"hashes"`
}

// Dependency links a version to another project. VersionID and ProjectID may
// be empty when the author did not set them.
type Dependency struct {
	ProjectID string `json:"project_id"`
	VersionID string `json:"version_id"`
	Type      string `json:"dependency_type"` // required, optional, incompatible or embedded
}

// PrimaryFile returns the file to install. Older versions mark none as
// primary, in which case Modrinth says to use the first.
func (v Version) PrimaryFile() (File, bool) {
	for _, f := range v.Files {
		if f.Primary {
			return f, true
		}
	}
	if len(v.Files) > 0 {
		return v.Files[0], true
	}
	return File{}, false
}

// Search finds projects.
func (c Client) Search(ctx context.Context, q Query) (SearchResult, error) {
	// Facets are an AND of ORs, written as nested JSON arrays.
	var facets [][]string
	add := func(key, value string) {
		if value != "" {
			facets = append(facets, []string{key + ":" + value})
		}
	}
	add("project_type", string(q.Type))
	add("versions", q.GameVersion)
	add("categories", q.Loader) // the search index files loaders under categories

	p := url.Values{}
	if q.Text != "" {
		p.Set("query", q.Text)
	}
	if facets != nil {
		p.Set("facets", jsonText(facets))
	}
	if q.Offset > 0 {
		p.Set("offset", strconv.Itoa(q.Offset))
	}
	if q.Limit > 0 {
		p.Set("limit", strconv.Itoa(q.Limit))
	}
	var r SearchResult
	err := c.get(ctx, "/search", p, &r)
	return r, err
}

// Versions lists a project's versions, newest first. Empty filters match all.
func (c Client) Versions(ctx context.Context, project, gameVersion, loader string) ([]Version, error) {
	p := url.Values{"include_changelog": {"false"}}
	if gameVersion != "" {
		p.Set("game_versions", jsonText([]string{gameVersion}))
	}
	if loader != "" {
		p.Set("loaders", jsonText([]string{loader}))
	}
	var v []Version
	err := c.get(ctx, "/project/"+url.PathEscape(project)+"/version", p, &v)
	return v, err
}

func (c Client) get(ctx context.Context, path string, p url.Values, v any) error {
	base := c.BaseURL
	if base == "" {
		base = "https://api.modrinth.com/v2"
	}
	return web.JSON(ctx, base+path+"?"+p.Encode(), v)
}

func jsonText(v any) string {
	b, _ := json.Marshal(v) // only called with strings, which cannot fail
	return string(b)
}
