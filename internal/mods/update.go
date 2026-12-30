package mods

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// PackInfo tells which version of which modpack an instance has.
type PackInfo struct {
	Site    string
	Project content.Project
	Version content.Version // only its ID and name
}

// PackOf returns the modpack of an instance, or nil if it has none.
func PackOf(d core.Dir, id string) *PackInfo {
	var r packRecord
	if err := core.ReadJSON(d.PackFile(id), &r); err != nil || r.Project == "" {
		return nil
	}
	return &PackInfo{r.Site, content.Project{ID: r.Project, Title: r.Title}, content.Version{ID: r.Version, Name: r.VersionName}}
}

// Better picks the update from the versions of a pack, newest first: a finished
// one for the same version of the game. It returns nil if there is none.
func (p PackInfo) Better(versions []content.Version, game string) *content.Version {
	newer, finished := versions, true
	if i := slices.IndexFunc(versions, func(v content.Version) bool { return v.ID == p.Version.ID }); i >= 0 {
		newer, finished = versions[:i], versions[i].Channel == "release"
	}
	for _, v := range newer {
		if slices.Contains(v.GameVersions, game) && (v.Channel == "release" || !finished) {
			return &v
		}
	}
	return nil
}

// Report tells what an update has left to the player.
type Report struct {
	Beside  []string // changed by the player and the pack: the pack's file is beside theirs
	Kept    []string // no longer in the pack, or the player has a version of their own
	Missing []Missing
}

// besideMark ends the names of files that the player should compare with theirs.
const besideMark = ".pack-new"

// decision is what an update does to the game folder.
type decision struct {
	put    map[string]string // files of the pack, by where they go
	drop   []string
	owned  map[string]string // hashes of the pack's files that will be there
	report Report
}

// decide compares three things: what the old version had put there, what is
// there now, and what the new version wants. Anything the player has changed,
// removed or turned off stays that way.
func decide(game string, before, after packRecord, wanted []content.PackFile, items []Item) (decision, error) {
	d := decision{put: map[string]string{}, owned: map[string]string{}}
	type state struct{ at, hash string } // empty if it is not there
	states := map[string]state{}
	look := func(name string) (state, error) {
		if s, ok := states[name]; ok {
			return s, nil
		}
		var s state
		for _, at := range []string{name, name + disabled} {
			sum, err := hashFile(filepath.Join(game, filepath.FromSlash(at)))
			if err == nil {
				s = state{at, sum}
				break
			}
			if !errors.Is(err, os.ErrNotExist) {
				return s, err
			}
		}
		states[name] = s
		return s, nil
	}
	earlier := map[string]string{} // path in the old version, by project
	for name, project := range before.Projects {
		if _, stays := after.Files[name]; !stays {
			earlier[project] = name
		}
	}
	// Windows and macOS see no difference between Mod.jar and mod.jar.
	recased := map[string]string{} // path in the old version, by the lower case one
	for name := range before.Files {
		if _, stays := after.Files[name]; !stays {
			recased[strings.ToLower(name)] = name
		}
	}
	optional := map[string]bool{}
	for _, f := range wanted {
		optional[f.Path] = f.Off
	}

	for _, name := range slices.Sorted(maps.Keys(after.Files)) {
		sum := after.Files[name]
		was, old := before.Files[name]
		now, err := look(name)
		if err != nil {
			return d, err
		}
		from, renamed := recased[strings.ToLower(name)]
		if renamed && !old {
			now = state{} // it is the old file that was found, if any
		} else if project := after.Projects[name]; project != "" {
			from, renamed = earlier[project]
		}
		switch project := after.Projects[name]; {
		case now.at != "" && now.hash == sum && sum != "":
			d.owned[name] = sum
		case now.at != "" && old && now.hash == was:
			d.put[now.at], d.owned[name] = name, sum
		case now.at != "":
			if !old || was != sum {
				d.put[name+besideMark] = name
				d.report.Beside = append(d.report.Beside, name)
			}
		case old: // the player has removed it
			if was != sum {
				d.report.Kept = append(d.report.Kept, name)
			}
		default:
			to := name
			if optional[name] {
				to += disabled
			}
			if renamed {
				past, err := look(from)
				if err != nil {
					return d, err
				}
				if past.at == "" || past.hash != before.Files[from] { // removed, or no longer the pack's
					d.report.Kept = append(d.report.Kept, name)
					continue
				}
				if to = name; strings.HasSuffix(past.at, disabled) {
					to += disabled
				}
			} else if project != "" && slices.ContainsFunc(items, func(i Item) bool { return i.Kind != content.DataPack && i.Same(after.Site, project) }) {
				d.report.Kept = append(d.report.Kept, name) // two of the same mod would not start
				continue
			}
			d.put[to], d.owned[name] = name, sum
		}
	}

	for _, name := range slices.Sorted(maps.Keys(before.Files)) {
		if _, stays := after.Files[name]; stays {
			continue
		}
		now, err := look(name)
		if err != nil {
			return d, err
		}
		// What the player has added may still need it.
		project := before.Projects[name]
		needed := project != "" && !slices.Contains(slices.Collect(maps.Values(after.Projects)), project) &&
			slices.ContainsFunc(items, func(i Item) bool { return !i.Pack && i.Site == after.Site && slices.Contains(i.Needs, project) })
		switch {
		case now.at == "":
		case now.hash == before.Files[name] && !needed:
			d.drop = append(d.drop, now.at)
		default:
			d.report.Kept = append(d.report.Kept, name)
		}
	}
	return d, nil
}

// UpdatePack changes an instance to another version of its modpack. Everything
// is downloaded before the first file changes, and an update that fails or is
// interrupted is undone.
func UpdatePack(ctx context.Context, d core.Dir, src content.Source, id string, v content.Version, j *Job) (Report, error) {
	var before packRecord
	if err := core.ReadJSON(d.PackFile(id), &before); err != nil {
		return Report{}, fmt.Errorf(lang.T("it is not known which modpack this instance has: %w"), err)
	}
	if before.Site != src.Name() {
		return Report{}, fmt.Errorf(lang.T("this modpack comes from %s"), before.Site)
	}
	if err := recoverUpdate(d.InstanceDir(id)); err != nil {
		return Report{}, err
	}
	o, err := openPack(ctx, d, src, content.Project{ID: before.Project, Title: before.Title}, v, j)
	if err != nil {
		return Report{}, err
	}
	defer o.close()

	stage := filepath.Join(d.InstanceDir(id), stageName)
	if err := os.RemoveAll(stage); err != nil {
		return Report{}, err
	}
	defer func() {
		if _, err := os.Lstat(filepath.Join(stage, planName)); err != nil { // or it is still needed to undo things
			os.RemoveAll(stage)
		}
	}()
	fresh := filepath.Join(stage, "files")
	if err := o.unpack(ctx, d, fresh); err != nil {
		return Report{}, err
	}
	game := d.GameDir(id)
	items, err := List(d, id)
	if err != nil {
		return Report{}, err
	}
	first, err := decide(game, before, o.record, o.files, items)
	if err != nil {
		return Report{}, err
	}
	used := map[string]bool{}
	for _, name := range first.put {
		used[name] = true
	}
	var list []download
	var total int64
	for _, f := range o.files {
		to := filepath.Join(fresh, filepath.FromSlash(f.Path))
		if _, err := os.Lstat(to); err == nil || !used[f.Path] { // the archive has it, or the instance
			continue
		}
		list = append(list, download{f.File, to, !installable(f.Path)})
		total += f.File.Size
	}
	j.done.Store(0)
	j.total.Store(total)
	if err := get(ctx, d, list, j); err != nil {
		return Report{}, err
	}
	for _, f := range list {
		rel, err := filepath.Rel(fresh, f.to)
		if err != nil {
			return Report{}, err
		}
		if name := filepath.ToSlash(rel); o.record.Files[name] == "" {
			if o.record.Files[name], err = hashFile(f.to); err != nil {
				return Report{}, err
			}
		}
	}

	// Downloading may have taken minutes, so look again.
	defer claim(d, id)()
	if items, err = List(d, id); err != nil {
		return Report{}, err
	}
	now, err := decide(game, before, o.record, o.files, items)
	if err != nil {
		return Report{}, err
	}
	var in core.Instance
	if err := core.ReadJSON(filepath.Join(d.InstanceDir(id), "instance.json"), &in); err != nil {
		return Report{}, err
	}
	o.setUp(&in)

	var moves []move
	gone := map[string]bool{}
	for _, at := range now.drop {
		moves = append(moves, move{To: "minecraft/" + at})
		gone[at] = true
	}
	for _, at := range slices.Sorted(maps.Keys(now.put)) {
		name := now.put[at]
		if _, err := os.Lstat(filepath.Join(fresh, filepath.FromSlash(name))); err != nil {
			return Report{}, errors.New(lang.T("the instance was changed during the update. Try again"))
		}
		moves = append(moves, move{From: "files/" + name, To: "minecraft/" + at})
	}
	// Items of files that stay as they are keep what is known about them.
	list2 := packItems(src.Name(), now.owned, o.known)
	for _, i := range items {
		at := i.folder() + "/" + i.File
		if _, ours := now.owned[at]; !ours && !gone[at] && !gone[at+disabled] {
			// From now on it is the player's, unless they had to fetch it.
			i.Pack = i.Pack && slices.ContainsFunc(o.record.Missing, func(m Missing) bool { return m.Path == at })
			list2 = append(list2, i)
		}
	}
	for name, v := range map[string]any{"instance.json": in, "content.json": slices.DeleteFunc(list2, func(i Item) bool { return i.Project == "" && !i.Pack }), "pack.json": o.record} {
		if err := core.WriteJSON(filepath.Join(stage, name), v); err != nil {
			return Report{}, err
		}
		moves = append(moves, move{From: name, To: name})
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	if err := carryOut(d.InstanceDir(id), moves); err != nil {
		return Report{}, err
	}

	// Files that the player had to fetch for the old version would be there twice.
	for _, m := range before.Missing {
		same := func(n Missing) bool { return n.Path == m.Path }
		if _, wanted := o.record.Files[m.Path]; m.Path == "" || wanted || slices.ContainsFunc(o.record.Missing, same) {
			continue
		}
		for _, at := range []string{m.Path, m.Path + disabled} {
			if file := filepath.Join(game, filepath.FromSlash(at)); fileThere(file) {
				if err := d.TrashFile(file); err != nil {
					return Report{}, err
				}
			}
		}
	}
	now.report.Missing = StillMissing(d, id)
	return now.report, nil
}

func fileThere(name string) bool {
	info, err := os.Lstat(name)
	return err == nil && info.Mode().IsRegular()
}

const (
	stageName = ".update"
	planName  = "plan.json"
	// incomingName begins the folders for mods that are being downloaded.
	incomingName = ".incoming-"
)

// move puts a file from the stage into the instance, or takes one away if From
// is empty. What was there goes to the stage.
type move struct {
	From string `json:"from,omitempty"`
	To   string `json:"to"`
}

// carryOut moves all files or none. The plan is on disk first, so that even
// after a power cut it is known what to undo. Removing it completes the update.
func carryOut(dir string, moves []move) error {
	stage := filepath.Join(dir, stageName)
	if err := os.MkdirAll(filepath.Join(stage, "old"), 0o755); err != nil {
		return err
	}
	plan := filepath.Join(stage, planName)
	if err := core.WriteJSON(plan, moves); err != nil {
		return err
	}
	err := func() error {
		for i, m := range moves {
			to := filepath.Join(dir, filepath.FromSlash(m.To))
			if err := core.Move(to, oldFile(stage, i)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if m.From == "" {
				continue
			}
			// The new file leaves its place first. That tells recoverUpdate that a file
			// at the target is the new one, even if it was only copied to another disk.
			next := oldFile(stage, i) + ".new"
			if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), os.Rename(filepath.Join(stage, filepath.FromSlash(m.From)), next)); err != nil {
				return err
			}
			if err := core.Move(next, to); err != nil {
				return err
			}
		}
		return os.Remove(plan)
	}()
	if err != nil {
		if undone := recoverUpdate(dir); undone != nil {
			return fmt.Errorf(lang.T("%w. It could not be undone either and is tried again at the next start: %w"), err, undone)
		}
	}
	return err
}

func oldFile(stage string, i int) string { return filepath.Join(stage, "old", fmt.Sprint(i)) }

// recoverUpdate undoes an update that did not come to its end. It may be
// interrupted as well, and starts over then.
func recoverUpdate(dir string) error {
	stage := filepath.Join(dir, stageName)
	var moves []move
	if err := core.ReadJSON(filepath.Join(stage, planName), &moves); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	for i, m := range slices.Backward(moves) {
		if !allowed(m.To) || m.From != "" && !allowed(m.From) {
			return errors.New(lang.T("the plan of an interrupted update is damaged"))
		}
		to := filepath.Join(dir, filepath.FromSlash(m.To))
		sweep(filepath.Dir(to))
		if from := filepath.Join(stage, filepath.FromSlash(m.From)); m.From != "" && !fileThere(from) {
			if fileThere(to) {
				if err := os.Remove(to); err != nil {
					return err
				}
			}
			// The new file is not needed any more, only the mark that it is gone.
			if err := core.WriteFile(from, nil); err != nil {
				return err
			}
		}
		if old := oldFile(stage, i); fileThere(old) {
			if err := core.Move(old, to); err != nil {
				return err
			}
		}
	}
	return errors.Join(os.Remove(filepath.Join(stage, planName)), os.RemoveAll(stage))
}

// sweep removes what core.Move leaves in a folder when it is interrupted. By then
// the file is whole in one of its places.
func sweep(folder string) {
	entries, _ := os.ReadDir(folder) // then there is nothing to remove
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), ".new-") {
			os.Remove(filepath.Join(folder, e.Name(), "x"))
			os.Remove(filepath.Join(folder, e.Name())) // only if nothing else is in it
		}
	}
}

// Recover undoes updates and installations that were interrupted when the
// launcher last ran. It is for the start, when none can be under way.
func Recover(d core.Dir) error {
	entries, err := os.ReadDir(d.Instances())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	errs := []error{err}
	for _, e := range entries {
		dir := filepath.Join(d.Instances(), e.Name())
		if err := recoverUpdate(dir); err != nil {
			errs = append(errs, fmt.Errorf(lang.T("the interrupted update of %q cannot be undone: %w"), e.Name(), err))
			continue
		}
		// Without a plan nothing has been changed.
		errs = append(errs, os.RemoveAll(filepath.Join(dir, stageName)))
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			if strings.HasPrefix(f.Name(), incomingName) {
				errs = append(errs, os.RemoveAll(filepath.Join(dir, f.Name())))
			}
		}
	}
	return errors.Join(errs...)
}
