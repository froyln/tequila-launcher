// Package curseforge is a client for the parts of the CurseForge API that the
// launcher uses. It needs an API key. See https://docs.curseforge.com.
package curseforge

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// BuildKey is a key that CurseForge issued to Tequila, for the releases to
// carry. It is set with
// -ldflags "-X github.com/froyln/tequila-launcher/internal/curseforge.BuildKey=...".
// A user's own key goes first.
var BuildKey string

// Client talks to CurseForge.
type Client struct {
	Key string
	// BaseURL replaces the API root, for tests.
	BaseURL string
}

var _ content.Source = Client{}

const minecraft = "432"

func (Client) Name() string  { return "CurseForge" }
func (Client) Filters() bool { return true }
func (Client) Kinds() []content.Kind {
	return []content.Kind{content.Mod, content.Modpack, content.ResourcePack, content.Shader, content.DataPack}
}

var classes = map[content.Kind]string{
	content.Mod: "6", content.Modpack: "4471", content.ResourcePack: "12", content.Shader: "6552", content.DataPack: "6945",
}

var loaders = map[string]string{"forge": "1", "liteloader": "3", "fabric": "4", "quilt": "5", "neoforge": "6"}

var orders = map[content.Sort]string{
	content.Downloads: "6", content.Popularity: "2", content.Updated: "3", content.Newest: "11",
}

// Categories lists the topics for one kind of project.
func (c Client) Categories(ctx context.Context, k content.Kind) ([]content.Category, error) {
	var r struct {
		Data []struct {
			ID     int
			Name   string
			Parent int `json:"parentCategoryId"`
		}
	}
	if err := c.get(ctx, "/categories", url.Values{"gameId": {minecraft}, "classId": {classes[k]}}, &r); err != nil {
		return nil, err
	}
	var list []content.Category
	for _, d := range r.Data {
		if strconv.Itoa(d.Parent) == classes[k] { // leave out categories of categories
			list = append(list, content.Category{ID: strconv.Itoa(d.ID), Name: d.Name})
		}
	}
	slices.SortFunc(list, func(a, b content.Category) int { return cmp.Compare(a.Name, b.Name) })
	return list, nil
}

// unknown reports whether the site has no files for a loader. Asked for one it
// does not know, it would answer with those for all others.
func unknown(loader string) bool {
	return loader == "ornithe" || loader == "legacy-fabric" || loader == "babric" || loader == "rift"
}

// Search finds projects.
func (c Client) Search(ctx context.Context, q content.Query) (content.Result, error) {
	if unknown(q.Loader) {
		return content.Result{}, nil
	}
	p := url.Values{"gameId": {minecraft}, "classId": {classes[q.Kind]}, "index": {strconv.Itoa(q.Offset)}}
	set := func(key, value string) {
		if value != "" {
			p.Set(key, value)
		}
	}
	set("searchFilter", q.Text)
	set("gameVersion", q.GameVersion)
	set("modLoaderType", loaders[q.Loader])
	if len(q.Categories) > 0 {
		p.Set("categoryIds", "["+strings.Join(q.Categories, ",")+"]")
	}
	sort := orders[q.Sort]
	if sort == "" && q.Text == "" {
		sort = orders[content.Popularity] // without words nothing is more relevant
	}
	if sort != "" {
		p.Set("sortField", sort)
		p.Set("sortOrder", "desc")
	}
	if q.Limit > 0 {
		p.Set("pageSize", strconv.Itoa(min(q.Limit, 50)))
	}
	var r struct {
		Data       []mod
		Pagination struct{ TotalCount int }
	}
	if err := c.get(ctx, "/mods/search", p, &r); err != nil {
		return content.Result{}, err
	}
	// The API refuses to go further than this.
	out := content.Result{Total: min(r.Pagination.TotalCount, 10000)}
	for _, d := range r.Data {
		out.Hits = append(out.Hits, d.project())
	}
	return out, nil
}

type mod struct {
	ID        int
	ClassID   int
	Name      string
	Summary   string
	Downloads float64 `json:"downloadCount"`
	Links     struct {
		Website string `json:"websiteUrl"`
	}
	Authors     []struct{ Name string }
	Logo        struct{ ThumbnailURL string }
	Screenshots []struct{ URL string }
}

func (d mod) project() content.Project {
	h := content.Project{ID: strconv.Itoa(d.ID), Title: d.Name, Description: d.Summary, Icon: d.Logo.ThumbnailURL, Downloads: int(d.Downloads)}
	if strings.HasPrefix(d.Links.Website, "https://www.curseforge.com/") {
		h.Page = d.Links.Website
	}
	if len(d.Authors) > 0 {
		h.Author = d.Authors[0].Name
	}
	if len(d.Screenshots) > 0 {
		h.Banner = d.Screenshots[0].URL
	}
	return h
}

// Project describes a single project.
func (c Client) Project(ctx context.Context, id string) (content.Project, error) {
	var r struct{ Data mod }
	err := c.get(ctx, "/mods/"+url.PathEscape(id), nil, &r)
	return r.Data.project(), err
}

// Versions lists the newest files of a project.
func (c Client) Versions(ctx context.Context, project, gameVersion, loader string) ([]content.Version, error) {
	if unknown(loader) {
		return nil, nil
	}
	p := url.Values{"pageSize": {"50"}}
	if gameVersion != "" {
		p.Set("gameVersion", gameVersion)
	}
	if l := loaders[loader]; l != "" {
		p.Set("modLoaderType", l)
	}
	var r struct {
		Data []file
	}
	if err := c.get(ctx, "/mods/"+url.PathEscape(project)+"/files", p, &r); err != nil {
		return nil, err
	}
	var list []content.Version
	for _, d := range r.Data {
		list = append(list, d.version(c.Key))
	}
	slices.SortStableFunc(list, func(a, b content.Version) int { return b.Published.Compare(a.Published) })
	return list, nil
}

type file struct {
	ID           int
	ModID        int
	DisplayName  string
	FileName     string
	ReleaseType  int
	FileDate     time.Time
	FileLength   int64
	DownloadURL  string
	GameVersions []string
	Hashes       []struct {
		Value string
		Algo  int
	}
	Dependencies []struct {
		ModID        int
		RelationType int
	}
}

func (d file) version(key string) content.Version {
	v := content.Version{
		ID: strconv.Itoa(d.ID), Name: d.DisplayName, Published: d.FileDate,
		File: content.File{URL: d.DownloadURL, Name: d.FileName, Size: d.FileLength},
	}
	// Its file servers ask for the key as well. Nobody else may see it.
	if u, err := url.Parse(d.DownloadURL); err == nil && u.Scheme == "https" && strings.HasSuffix(u.Hostname(), ".forgecdn.net") {
		v.File.Header = map[string]string{"X-Api-Key": key}
	}
	if d.ReleaseType >= 1 && d.ReleaseType <= 3 {
		v.Channel = [...]string{"release", "beta", "alpha"}[d.ReleaseType-1]
	}
	// Loaders, sides and Java versions are mixed in with the game's.
	for _, g := range d.GameVersions {
		if l := strings.ToLower(g); loaders[l] != "" {
			v.Loaders = append(v.Loaders, l)
		} else if g != "" && g[0] >= '0' && g[0] <= '9' {
			v.GameVersions = append(v.GameVersions, g)
		}
	}
	slices.SortFunc(v.GameVersions, content.CompareGames)
	for _, h := range d.Hashes {
		if h.Algo == 1 {
			v.File.SHA1 = h.Value
		}
	}
	for _, dep := range d.Dependencies {
		if dep.RelationType == 2 || dep.RelationType == 3 {
			v.Dependencies = append(v.Dependencies, content.Dependency{ProjectID: strconv.Itoa(dep.ModID), Required: dep.RelationType == 3})
		}
	}
	return v
}

// Lookup describes many files at once. Those that are gone are left out.
func (c Client) Lookup(ctx context.Context, ids []string) (map[string]content.Found, error) {
	question := struct {
		FileIDs []int `json:"fileIds"`
	}{}
	for _, id := range ids {
		n, err := strconv.Atoi(id)
		if err != nil {
			return nil, err
		}
		question.FileIDs = append(question.FileIDs, n)
	}
	var files struct{ Data []file }
	if err := c.ask(ctx, "/mods/files", question, &files); err != nil {
		return nil, err
	}
	about := struct {
		ModIDs []int `json:"modIds"`
	}{}
	for _, f := range files.Data {
		if !slices.Contains(about.ModIDs, f.ModID) {
			about.ModIDs = append(about.ModIDs, f.ModID)
		}
	}
	var mods struct{ Data []mod }
	if len(about.ModIDs) > 0 {
		if err := c.ask(ctx, "/mods", about, &mods); err != nil {
			return nil, err
		}
	}
	found := map[string]content.Found{}
	for _, f := range files.Data {
		i := slices.IndexFunc(mods.Data, func(m mod) bool { return m.ID == f.ModID })
		if i < 0 {
			continue
		}
		out := content.Found{Project: mods.Data[i].project(), Version: f.version(c.Key)}
		for kind, class := range classes {
			if class == strconv.Itoa(mods.Data[i].ClassID) {
				out.Kind = kind
			}
		}
		found[strconv.Itoa(f.ID)] = out
	}
	return found, nil
}

func (c Client) ask(ctx context.Context, path string, question, v any) error {
	return explain(web.Ask(ctx, cmp.Or(c.BaseURL, root)+path, http.Header{"X-Api-Key": {c.Key}}, question, v))
}

const root = "https://api.curseforge.com/v1"

func (c Client) get(ctx context.Context, path string, p url.Values, v any) error {
	return explain(web.JSONWith(ctx, cmp.Or(c.BaseURL, root)+path+"?"+p.Encode(), http.Header{"X-Api-Key": {c.Key}}, v))
}

// explain tells what a refusal means here.
func explain(err error) error {
	var status *web.StatusError
	if errors.As(err, &status) && (status.Code == http.StatusForbidden || status.Code == http.StatusUnauthorized) {
		return errors.New(lang.T("CurseForge did not accept the key. Check it in Settings, under Discover."))
	}
	return err
}
