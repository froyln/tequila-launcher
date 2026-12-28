// Package content describes mods, modpacks and other projects in the same way
// for every site they come from.
package content

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Kind is what a project is.
type Kind string

const (
	Mod          Kind = "mod"
	Modpack      Kind = "modpack"
	ResourcePack Kind = "resourcepack"
	Shader       Kind = "shader"
	DataPack     Kind = "datapack"
)

// Sort is the order of search results.
type Sort int

const (
	Relevance Sort = iota
	Downloads
	Popularity
	Updated
	Newest
)

// Query describes a search. Empty fields do not filter.
type Query struct {
	Text        string
	Kind        Kind
	GameVersion string
	Loader      string
	Categories  []string // IDs; a project has to be in all of them
	Sort        Sort
	Offset      int
	Limit       int
}

// Category is a topic that projects are filed under.
type Category struct {
	ID    string
	Name  string
	Group string // a heading, if the site has more than one
}

// Project is a search result.
type Project struct {
	ID          string
	Title       string
	Description string
	Author      string
	Page        string // address of its web page
	Icon        string // address of its icon
	Banner      string // address of a wide picture, if there is one
	Downloads   int
	Color       uint32 // average colour of the icon, 0xRRGGBB, or 0
}

// Result is one page of results.
type Result struct {
	Hits  []Project
	Total int
}

// Version is one published version of a project.
type Version struct {
	ID           string
	Name         string
	Channel      string // release, beta or alpha
	Published    time.Time
	GameVersions []string
	Loaders      []string
	File         File
	Dependencies []Dependency
}

// File is what gets installed. URL is empty when the author only allows
// downloads from the web page.
type File struct {
	URL, Name    string
	Size         int64
	SHA1, SHA512 string
	Header       map[string]string // to send with the download
}

// Dependency links a version to another project.
type Dependency struct {
	ProjectID string
	VersionID string // empty when any version will do
	Required  bool
}

// Source is a site to find projects on.
type Source interface {
	Name() string
	// Kinds lists what the site has. Filters reports whether it can sort and
	// filter, or only search by name.
	Kinds() []Kind
	Filters() bool
	Categories(ctx context.Context, k Kind) ([]Category, error)
	Search(ctx context.Context, q Query) (Result, error)
	// Project describes a single one.
	Project(ctx context.Context, id string) (Project, error)
	// Versions lists a project's versions, newest first.
	Versions(ctx context.Context, project, gameVersion, loader string) ([]Version, error)
}

var release = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+$`)

// IsRelease tells releases like "1.21.1" from snapshots.
func IsRelease(game string) bool { return release.MatchString(game) }

// CompareGames orders releases by age, "1.9" before "1.21".
func CompareGames(a, b string) int {
	return slices.CompareFunc(strings.Split(a, "."), strings.Split(b, "."), func(x, y string) int {
		m, _ := strconv.Atoi(x)
		n, _ := strconv.Atoi(y)
		return cmp.Or(cmp.Compare(m, n), cmp.Compare(x, y))
	})
}

// Found is a version with the project that it belongs to.
type Found struct {
	Kind    Kind
	Project Project
	Version Version
}

// Pack is what a modpack consists of, without the files that come inside of it.
type Pack struct {
	Name, Version string // as its author wrote them in the archive
	GameVersion   string
	Loader        string
	LoaderVersion string
	MemoryMB      int // that it asks for, or 0
	Files         []PackFile
}

// PackFile is a file that a modpack wants in the game folder.
type PackFile struct {
	Path string // with slashes
	Off  bool   // the player has to turn it on
	File File   // without an address if it can only be downloaded from the page
	Page string
	From *Found // if known
}
