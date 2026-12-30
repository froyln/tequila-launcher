// Package mods installs mods, resource packs, shaders and data packs into instances, with
// everything they need, and keeps a list of what came from where.
package mods

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// Kinds are what can be installed.
var Kinds = []content.Kind{content.Mod, content.ResourcePack, content.Shader, content.DataPack}

// folders are where the game looks for each kind, and what the files end in. The
// one for data packs is in the folder of a world.
var folders = map[content.Kind][2]string{
	content.Mod: {"mods", ".jar"}, content.ResourcePack: {"resourcepacks", ".zip"}, content.Shader: {"shaderpacks", ".zip"},
	content.DataPack: {"datapacks", ".zip"},
}

// disabled is what other launchers add to files that the game should not load,
// too.
const disabled = ".disabled"

// Item is something in an instance. Files that the user has put there
// themselves only have a kind and a file.
type Item struct {
	Kind  content.Kind `json:"kind"`
	File  string       `json:"file"`            // its name when it is turned on, perhaps with a folder for the version of the game
	World string       `json:"world,omitempty"` // folder of the world, for data packs

	Site        string    `json:"site,omitempty"`
	Project     string    `json:"project,omitempty"`
	Title       string    `json:"title,omitempty"`
	Icon        string    `json:"icon,omitempty"`
	Color       uint32    `json:"color,omitempty"`
	Page        string    `json:"page,omitempty"`
	Version     string    `json:"version,omitempty"`
	VersionName string    `json:"versionName,omitempty"`
	Published   time.Time `json:"published,omitzero"`
	Needs       []string  `json:"needs,omitempty"` // other projects of the same site

	Pack bool `json:"pack,omitempty"` // it came with the modpack
	Off  bool `json:"-"`

	WorldName string `json:"-"`
}

// Name is the title, or the name of the file if there is none.
func (i Item) Name() string { return cmp.Or(i.Title, path.Base(i.File)) }

// usable reports whether the game can use a file of that name, once it is on.
func usable(kind content.Kind, name string) bool {
	return kind == content.Mod && core.IsMod(name) || strings.EqualFold(filepath.Ext(name), folders[kind][1])
}

// ByHand reports whether the user put it there and nobody has looked yet what it
// is, or no site knows it. Data packs are not looked up, as they are rarely many.
func (i Item) ByHand() bool { return i.Project == "" && !i.Pack && i.Kind != content.DataPack }

// Same reports whether both are the same project.
func (i Item) Same(site, project string) bool {
	return project != "" && i.Site == site && i.Project == project
}

// NeededBy names the items that are on and need this one. A data pack is only
// there for others in the same world.
func (i Item) NeededBy(all []Item) (names []string) {
	for _, o := range all {
		if i.Kind == content.DataPack && (o.Kind != i.Kind || o.World != i.World) {
			continue
		}
		if !o.Off && o.Site == i.Site && slices.Contains(o.Needs, i.Project) {
			names = append(names, o.Name())
		}
	}
	return names
}

// folder is where the item is, from the game folder and with slashes.
func (i Item) folder() string {
	if i.Kind == content.DataPack {
		return "saves/" + i.World + "/" + folders[i.Kind][0]
	}
	return folders[i.Kind][0]
}

func (i Item) path(d core.Dir, id string) string {
	name := i.File
	if i.Off {
		name += disabled
	}
	return filepath.Join(d.GameDir(id), filepath.FromSlash(i.folder()), name)
}

// busy has a lock for each instance, by its folder.
var busy sync.Map

// claim lets one change at a time happen in an instance, as each reads the list
// and writes it back. The function it returns ends the claim.
func claim(d core.Dir, id string) (release func()) {
	mu, _ := busy.LoadOrStore(d.InstanceDir(id), new(sync.Mutex))
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

// List returns what an instance has, sorted by name. The folders decide: what
// the user removed there is gone, and what they added is listed.
func List(d core.Dir, id string) ([]Item, error) {
	var known []Item
	if err := core.ReadJSON(d.ContentFile(id), &known); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf(lang.T("the list of installed mods cannot be read: %w"), err)
	}
	type key struct {
		kind        content.Kind
		world, file string
	}
	entries := make(map[key]Item, len(known))
	for _, k := range slices.Backward(known) { // the first counts
		entries[key{k.Kind, k.World, k.File}] = k
	}
	var list []Item
	var places []Item // one for each folder
	for _, kind := range Kinds {
		if kind != content.DataPack {
			places = append(places, Item{Kind: kind})
		}
	}
	for _, folder := range d.ModFolders(id)[1:] {
		places = append(places, Item{Kind: content.Mod, File: folder})
	}
	worlds, err := Worlds(d, id)
	if err != nil {
		return nil, err
	}
	for _, w := range worlds {
		places = append(places, Item{Kind: content.DataPack, World: w.Folder, WorldName: w.Name})
	}
	for _, place := range places {
		kind := place.Kind
		files, err := os.ReadDir(filepath.Join(d.GameDir(id), filepath.FromSlash(place.folder()), place.File))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		for _, f := range files {
			name, off := strings.CutSuffix(f.Name(), disabled)
			if f.IsDir() || !usable(kind, name) {
				continue
			}
			name = path.Join(place.File, name)
			it := place
			it.File = name
			if k, ok := entries[key{kind, place.World, name}]; ok {
				it = k
			}
			it.Off, it.WorldName = off, place.WorldName
			list = append(list, it)
		}
	}
	slices.SortStableFunc(list, func(a, b Item) int {
		return strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
	})
	return list, nil
}

// save writes down where things came from. Files of the user need no entry.
func save(d core.Dir, id string, list []Item) error {
	list = slices.DeleteFunc(slices.Clone(list), func(i Item) bool { return i.Project == "" && !i.Pack })
	return core.WriteJSON(d.ContentFile(id), list)
}

// Turn switches an item on or off.
func Turn(d core.Dir, id string, it Item, on bool) error {
	defer claim(d, id)()
	return turn(d, id, it, on)
}

func turn(d core.Dir, id string, it Item, on bool) error {
	to := it
	to.Off = !on
	if to.Off == it.Off {
		return nil
	}
	if _, err := os.Lstat(to.path(d, id)); err == nil {
		return fmt.Errorf(lang.T("there is a second file for %s in the folder. Remove one of them first"), it.Name())
	}
	return os.Rename(it.path(d, id), to.path(d, id))
}

// Remove moves an item to the trash.
func Remove(d core.Dir, id string, it Item) error {
	defer claim(d, id)()
	if err := d.TrashFile(it.path(d, id)); err != nil {
		return err
	}
	list, err := List(d, id)
	if err != nil {
		return err
	}
	return save(d, id, list)
}

// loadersFor returns the loaders whose files an instance can use, best first.
func loadersFor(in core.Instance, kind content.Kind) []string {
	switch {
	case kind == content.DataPack:
		return []string{string(content.DataPack)} // Modrinth lists them like a loader
	case kind != content.Mod:
		return []string{""}
	case in.Loader == core.Quilt:
		return []string{string(core.Quilt), string(core.Fabric)}
	case in.Loader == core.Babric:
		return []string{string(core.Babric), string(core.Fabric)}
	case in.Loader == core.NeoForge && in.GameVersion == "1.20.1": // it had just left Forge
		return []string{string(core.NeoForge), string(core.Forge)}
	}
	return []string{string(in.Loader.ModsFor())}
}

// Fits reports whether a version is made for an instance.
func Fits(v content.Version, kind content.Kind, in core.Instance) bool {
	if !slices.Contains(v.GameVersions, in.GameVersion) {
		return false
	}
	if kind == content.DataPack && len(v.Loaders) == 0 { // as on CurseForge
		return true
	}
	return kind != content.Mod && kind != content.DataPack || slices.ContainsFunc(loadersFor(in, kind), func(l string) bool { return slices.Contains(v.Loaders, l) })
}

// fitting lists the versions of a project for an instance, newest first.
func fitting(ctx context.Context, src content.Source, in core.Instance, kind content.Kind, project string) ([]content.Version, error) {
	for _, l := range loadersFor(in, kind) {
		list, err := src.Versions(ctx, project, in.GameVersion, l)
		if err != nil || len(list) > 0 {
			return list, err
		}
	}
	return nil, nil
}

// Best returns the newest finished version, or else the newest one.
func Best(list []content.Version) content.Version {
	return list[max(slices.IndexFunc(list, func(v content.Version) bool { return v.Channel == "release" }), 0)]
}

// Want is what the user asks for.
type Want struct {
	Kind    content.Kind
	World   string // folder of the world, for data packs
	Project content.Project
	Version *content.Version // nil for the best one
}

// For reports whether this would replace an item of the same site. A project
// can be a mod and a data pack, and a data pack can be in several worlds.
func (w Want) For(i Item) bool { return w.is(i.Kind, i.World, i.Project) }

func (w Want) is(kind content.Kind, world, project string) bool {
	return w.Project.ID == project && (w.Kind == content.DataPack) == (kind == content.DataPack) && w.World == world
}

// step is one file to get.
type step struct {
	kind    content.Kind
	world   string
	project content.Project
	version content.Version
}

// plan finds the versions to install for what is wanted and everything it
// needs. What is there already stays, unless a newer version is asked for.
func plan(ctx context.Context, src content.Source, in core.Instance, have []Item, wants []Want) ([]step, error) {
	var steps []step
	type need struct {
		Want
		pin string // the version that is asked for, if it matters
		by  string // what needs it
	}
	var queue []need
	for _, w := range wants {
		queue = append(queue, need{Want: w})
	}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		id := n.Project.ID
		if n.by != "" && n.Kind == content.DataPack {
			// What a data pack needs is either another one or a mod.
			list, err := fitting(ctx, src, in, n.Kind, id)
			if err != nil {
				return nil, err
			}
			if len(list) == 0 {
				n.Kind, n.World = content.Mod, ""
			}
		}
		at := slices.IndexFunc(steps, func(s step) bool { return n.is(s.kind, s.world, s.project.ID) })
		there := slices.IndexFunc(have, func(i Item) bool { return i.Site == src.Name() && n.For(i) })
		if n.by != "" && n.pin == "" && (at >= 0 || there >= 0) {
			continue
		}
		if n.Kind == content.Mod && in.Loader == core.Vanilla {
			return nil, fmt.Errorf(lang.T("%s needs a mod, and %s has no mod loader. Edit it and choose one, such as Fabric"), n.by, in.Name)
		}
		v := n.Version
		if v == nil {
			list, err := fitting(ctx, src, in, n.Kind, id)
			if err != nil {
				return nil, err
			}
			if len(list) == 0 {
				if n.Project.Title == "" {
					n.Project, _ = src.Project(ctx, id) // only for its name
				}
				text := lang.T("%s has no version for %s", cmp.Or(n.Project.Title, lang.T("something it needs")), describe(in, n.Kind))
				if n.by != "" {
					text = lang.T("%s needs another mod. %s", n.by, text)
				}
				return nil, errors.New(text)
			}
			chosen := Best(list)
			if i := slices.IndexFunc(list, func(v content.Version) bool { return v.ID == n.pin }); i >= 0 {
				chosen = list[i]
			}
			v = &chosen
		}
		if n.by != "" && (at >= 0 && !v.Published.After(steps[at].version.Published) ||
			at < 0 && there >= 0 && !v.Published.After(have[there].Published)) {
			continue
		}
		if n.Project.Title == "" {
			p, err := src.Project(ctx, id)
			if err != nil {
				return nil, err
			}
			n.Project = p
		}
		s := step{n.Kind, n.World, n.Project, *v}
		if at >= 0 {
			steps[at] = s
		} else {
			steps = append(steps, s)
		}
		for _, dep := range v.Dependencies {
			if !dep.Required {
				continue
			}
			if dep.ProjectID == "" {
				return nil, fmt.Errorf(lang.T("%s needs something that %s does not name. Look at its page"), n.Project.Title, src.Name())
			}
			next := Want{Kind: content.Mod, Project: content.Project{ID: dep.ProjectID}}
			if n.Kind == content.DataPack {
				next.Kind, next.World = n.Kind, n.World
			}
			queue = append(queue, need{next, dep.VersionID, n.Project.Title})
		}
	}
	return steps, nil
}

func describe(in core.Instance, kind content.Kind) string {
	if kind != content.Mod {
		return "Minecraft " + in.GameVersion
	}
	return in.Loader.String() + " " + in.GameVersion
}

// Job tells how far an installation is.
type Job struct {
	// Local tells where files are that the player has downloaded, by SHA-1.
	Local map[string]string

	done, total atomic.Int64
}

func (j *Job) local(f content.File) string {
	if f.SHA1 == "" {
		return ""
	}
	return j.Local[strings.ToLower(f.SHA1)]
}

// Expect sets how many bytes there are to do, for work of other packages.
func (j *Job) Expect(total int64) { j.total.Store(total) }

// Add counts bytes that are done.
func (j *Job) Add(n int64) { j.done.Add(n) }

// Part goes from 0 to 1.
func (j *Job) Part() float32 {
	total := j.total.Load()
	if total <= 0 {
		return 0
	}
	return min(float32(j.done.Load())/float32(total), 1)
}

// scheme is how all files have to be sent.
var scheme = "https://"

// check makes sure that a file comes from a safe address, if it has one, and
// that its name does not lead out of the folder.
func (s step) check() error {
	f, end := s.version.File, folders[s.kind][1]
	switch {
	case f.URL != "" && !strings.HasPrefix(f.URL, scheme):
		return fmt.Errorf(lang.T("the address of %s is not safe"), s.project.Title)
	case !filepath.IsLocal(f.Name) || filepath.Base(f.Name) != f.Name || strings.ContainsAny(f.Name, `/\:`) || strings.HasPrefix(f.Name, "."):
		return fmt.Errorf(lang.T("the file of %s has a name that is not allowed"), s.project.Title)
	case !usable(s.kind, f.Name):
		return fmt.Errorf(lang.T("%s is not a %s file, so the game could not use it"), f.Name, end)
	}
	return nil
}

// Install gets what is wanted and everything it needs, and returns what is new.
// Until all files have arrived, the instance stays as it is.
func Install(ctx context.Context, d core.Dir, src content.Source, in core.Instance, wants []Want, j *Job) ([]Item, error) {
	defer claim(d, in.ID)()
	worlds, err := Worlds(d, in.ID)
	if err != nil {
		return nil, err
	}
	names := map[string]string{} // by folder
	for _, w := range worlds {
		names[w.Folder] = w.Name
	}
	for _, w := range wants {
		if w.Kind == content.DataPack && names[w.World] == "" {
			return nil, fmt.Errorf(lang.T("%s has no such world any more"), in.Name)
		}
		if w.Kind == content.Mod && in.Loader == core.Vanilla {
			return nil, fmt.Errorf(lang.T("%s has no mod loader. Edit it and choose one, such as Fabric"), in.Name)
		}
	}
	have, err := List(d, in.ID)
	if err != nil {
		return nil, err
	}
	steps, err := plan(ctx, src, in, have, wants)
	if err != nil {
		return nil, err
	}
	// Something it needs may already be there from another site, or by hand.
	steps = slices.DeleteFunc(steps, func(s step) bool {
		asked := slices.ContainsFunc(wants, func(w Want) bool { return w.is(s.kind, s.world, s.project.ID) })
		return !asked && slices.ContainsFunc(have, func(i Item) bool {
			return i.Kind == s.kind && i.World == s.world && i.File == s.version.File.Name && !i.Same(src.Name(), s.project.ID)
		})
	})
	var total int64
	var blocked []Missing
	for _, s := range steps {
		if err := s.check(); err != nil {
			return nil, err
		}
		if f := s.version.File; f.URL == "" && j.local(f) == "" {
			blocked = append(blocked, webOnly(src.Name(), s.project, s.version))
		}
		total += s.version.File.Size
	}
	if len(blocked) > 0 {
		return nil, &WebOnly{src.Name(), blocked}
	}
	j.total.Store(total)

	incoming, err := os.MkdirTemp(d.InstanceDir(in.ID), incomingName)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(incoming)
	var files []download
	for i, s := range steps {
		files = append(files, download{s.version.File, filepath.Join(incoming, fmt.Sprint(i)), false})
	}
	if err := get(ctx, d, files, j); err != nil {
		return nil, err
	}

	var added []Item
	for i, s := range steps {
		it := Item{Kind: s.kind, World: s.world, WorldName: names[s.world], File: s.version.File.Name, Site: src.Name(), Project: s.project.ID, Title: s.project.Title,
			Icon: s.project.Icon, Color: s.project.Color, Page: s.project.Page,
			Version: s.version.ID, VersionName: s.version.Name, Published: s.version.Published}
		it.Needs = needs(s.version)
		// The folder may be on another disk, so the file is brought there while the
		// old version is still in place.
		next := filepath.Join(filepath.Dir(it.path(d, in.ID)), fmt.Sprint(incomingName, i))
		if err := errors.Join(os.MkdirAll(filepath.Dir(next), 0o755), core.Move(filepath.Join(incoming, fmt.Sprint(i)), next)); err != nil {
			return nil, err
		}
		defer os.Remove(next) // no effect once renamed
		// The old version goes, wherever it came from.
		var old []Item
		have = slices.DeleteFunc(have, func(o Item) bool {
			if o.Kind != it.Kind || o.World != it.World || !o.Same(it.Site, it.Project) && o.File != it.File {
				return false
			}
			it.Off = it.Off || o.Off && slices.ContainsFunc(wants, func(w Want) bool { return w.For(it) })
			old = append(old, o)
			return true
		})
		to := it.path(d, in.ID)
		drop := func(o Item) error {
			gone := os.Remove
			if o.Project == "" && !o.Pack { // it is the user's own
				gone = d.TrashFile
			}
			if err := gone(o.path(d, in.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		}
		// One with the same name has to make room first, and others go last. To
		// Windows and macOS, names in capitals are the same.
		inPlace := func(o Item) bool { return strings.EqualFold(o.path(d, in.ID), to) }
		if at := slices.IndexFunc(old, inPlace); at >= 0 {
			if err := drop(old[at]); err != nil {
				return nil, err
			}
		}
		if err := os.Rename(next, to); err != nil {
			return nil, err
		}
		for _, o := range old {
			if !inPlace(o) {
				if err := drop(o); err != nil {
					return nil, err
				}
			}
		}
		have, added = append(have, it), append(added, it)
		if err := save(d, in.ID, have); err != nil {
			return nil, err
		}
	}
	return added, wake(d, in.ID, have, added)
}

// needs lists the projects that a version cannot do without.
func needs(v content.Version) (list []string) {
	for _, dep := range v.Dependencies {
		if dep.Required && dep.ProjectID != "" {
			list = append(list, dep.ProjectID)
		}
	}
	return list
}

// wake turns on what the new items need.
func wake(d core.Dir, id string, have, added []Item) error {
	for _, it := range have {
		if it.Off && !slices.ContainsFunc(added, func(a Item) bool { return a.Same(it.Site, it.Project) }) && len(it.NeededBy(added)) > 0 {
			if err := turn(d, id, it, true); err != nil {
				return err
			}
		}
	}
	return nil
}

type download struct {
	file content.File
	to   string
	own  bool // not a mod or pack, so the instance may write to it
}

// shared reports whether instances can have one copy of the file.
func (f download) shared() bool {
	ext := filepath.Ext(f.file.Name)
	return !f.own && f.file.SHA1 != "" && (core.IsMod(f.file.Name) || strings.EqualFold(ext, ".zip"))
}

// get downloads files, several at a time. The first error ends it. Those that
// another instance or the player has are not downloaded.
func get(ctx context.Context, d core.Dir, files []download, j *Job) error {
	files, err := take(ctx, d, files, j)
	if err != nil {
		return err
	}
	files = slices.DeleteFunc(files, func(f download) bool {
		from := j.local(f.file)
		if err != nil || from == "" {
			return false
		}
		if err = copyIn(ctx, d, from, f.to, f.file.SHA1, f.shared()); err == nil {
			j.Add(f.file.Size)
		}
		return err == nil
	})
	if err != nil {
		return err
	}
	if len(files) > 0 {
		var total int64
		for _, f := range files {
			total += f.file.Size
		}
		if err := core.Room(filepath.Dir(files[0].to), total); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	slots := make(chan struct{}, web.Parallel)
	var wg sync.WaitGroup
	for _, f := range files {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			if err := web.SaveWith(ctx, f.file.URL, f.file.Header, f.to, f.file.SHA1, func(n int64) { j.done.Add(n) }); err != nil {
				cancel(err)
			} else if f.shared() {
				_, _ = d.Share(ctx, f.to, f.file.SHA1) // only saves space
			}
		})
	}
	wg.Wait()
	return context.Cause(ctx)
}

// take gets what is in the store, and returns the other files.
func take(ctx context.Context, d core.Dir, files []download, j *Job) (others []download, err error) {
	got := make([]bool, len(files))
	slots := make(chan struct{}, 4) // it is the disk that takes its time
	var wg sync.WaitGroup
	for i, f := range files {
		if !f.shared() {
			continue
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if got[i] = d.Take(ctx, f.file.SHA1, f.to); got[i] {
				j.Add(f.file.Size)
			}
		})
	}
	wg.Wait()
	for i, f := range files {
		if !got[i] {
			others = append(others, f)
		}
	}
	return others, ctx.Err()
}

// Updates finds newer versions for what is installed, except for what belongs to
// a modpack, as its author chose versions that go together. The result has a Want for
// each, by site. What the sites do not answer for is told in the error, next to
// what was found.
func Updates(ctx context.Context, d core.Dir, sources []content.Source, in core.Instance, items []Item) (map[string][]Want, error) {
	items = outdated(ctx, d, sources, in, items)
	found := map[string][]Want{}
	var errs []error
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for _, it := range items {
		at := slices.IndexFunc(sources, func(s content.Source) bool { return s.Name() == it.Site })
		if at < 0 || it.Project == "" || it.Pack {
			continue
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			list, err := fitting(ctx, sources[at], in, it.Kind, it.Project)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			if len(list) == 0 {
				return
			}
			if v := Best(list); v.ID != it.Version && v.Published.After(it.Published) {
				found[it.Site] = append(found[it.Site], Want{it.Kind, it.World, content.Project{ID: it.Project, Title: it.Title, Icon: it.Icon, Color: it.Color, Page: it.Page}, &v})
			}
		})
	}
	wg.Wait()
	if len(errs) > 0 {
		return found, errs[0]
	}
	return found, nil
}

// Bulk is a site that can tell for many files at once, by their SHA-1, which
// version of the same project is the newest for a version of the game.
type Bulk interface {
	Newest(ctx context.Context, hashes []string, gameVersion string, loaders []string) (map[string]content.Found, error)
}

// outdated leaves out what is the newest version of any kind, where a site can
// tell for many at once. The others need a request each, and Modrinth only
// allows 300 a minute. What is not certain stays.
func outdated(ctx context.Context, d core.Dir, sources []content.Source, in core.Instance, items []Item) []Item {
	type group struct {
		site int
		kind content.Kind
	}
	hashes := make([]string, len(items))
	groups := map[group][]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4) // it is the disk that takes its time
	for i, it := range items {
		at := slices.IndexFunc(sources, func(s content.Source) bool { return s.Name() == it.Site })
		if at < 0 || it.Project == "" || it.Pack {
			continue
		}
		if _, ok := sources[at].(Bulk); !ok {
			continue
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			sum, err := core.HashFile(ctx, it.path(d, in.ID))
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			hashes[i] = sum
			groups[group{at, it.Kind}] = append(groups[group{at, it.Kind}], sum)
		})
	}
	wg.Wait()
	newest := map[content.Kind]map[string]content.Found{}
	for g, sums := range groups {
		loaders := slices.DeleteFunc(loadersFor(in, g.kind), func(l string) bool { return l == "" })
		found, err := sources[g.site].(Bulk).Newest(ctx, sums, in.GameVersion, loaders)
		if err != nil {
			continue
		}
		if newest[g.kind] == nil {
			newest[g.kind] = found
		} else {
			maps.Copy(newest[g.kind], found)
		}
	}
	var rest []Item
	for i, it := range items {
		f, ok := newest[it.Kind][hashes[i]]
		if !ok || f.Project.ID != it.Project || f.Version.ID != it.Version && f.Version.Published.After(it.Published) {
			rest = append(rest, it)
		}
	}
	return rest
}
