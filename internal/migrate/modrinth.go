package migrate

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/sqlite"
)

// modrinth lists the instances in a folder of the Modrinth App. It has a
// database for what other launchers write into files. Only the tables named
// here are read, and not those with accounts.
func modrinth(folder string) ([]Old, error) {
	d, err := sqlite.Open(filepath.Join(folder, "app.db"))
	if err != nil {
		return nil, err
	}
	defer d.Close()
	settings, err := d.Rows("settings")
	if err != nil {
		return nil, err
	}
	if len(settings) > 0 {
		folder = cmp.Or(settings[0].Text("custom_dir"), folder)
	}
	var list []Old
	add := func(path, name, game, loader, version, group string, times sqlite.Row, memory int64) {
		o := Old{Launcher: "Modrinth App", game: filepath.Join(folder, "profiles", path)}
		if !filepath.IsLocal(path) || game == "" || !isDir(o.game) {
			return
		}
		o.In = core.Instance{Name: tidyName(cmp.Or(name, path)), Group: group, GameVersion: game, Loader: core.Loader(strings.ToLower(loader)), LoaderVersion: version}
		if !slices.Contains(core.Loaders, o.In.Loader) {
			o.In.Loader = core.Vanilla
			o.Lacks = []string{loader}
		}
		if o.In.Loader == core.Vanilla {
			o.In.LoaderVersion = ""
		}
		if played := times.Int("last_played"); played > 0 {
			o.In.Played = time.Unix(played, 0).UTC()
		}
		// The app counts what it has told Modrinth and what it has not yet.
		o.In.PlayedSeconds = max(times.Int("submitted_time_played")+times.Int("recent_time_played"), 0)
		if memory > 0 {
			o.In.MemoryMB = memoryOf(memory)
		}
		list = append(list, o)
	}

	instances, err := d.Rows("instances")
	if err != nil { // from before the summer of 2026
		profiles, err := d.Rows("profiles")
		if err != nil {
			return nil, err
		}
		for _, p := range profiles {
			var groups []string
			if json.Unmarshal([]byte(p.Text("groups")), &groups) != nil || len(groups) == 0 {
				groups = []string{""}
			}
			add(p.Text("path"), p.Text("name"), p.Text("game_version"), p.Text("mod_loader"), p.Text("mod_loader_version"), groups[0], p, p.Int("override_mc_memory_max"))
		}
		return list, nil
	}
	sets, err := d.Rows("instance_content_sets")
	if err != nil {
		return nil, err
	}
	// Groups are nice to have.
	groups, _ := d.Rows("instance_groups")
	members, _ := d.Rows("instance_group_memberships")
	find := func(rows []sqlite.Row, column, value string) sqlite.Row {
		if i := slices.IndexFunc(rows, func(r sqlite.Row) bool { return r.Text(column) == value }); i >= 0 {
			return rows[i]
		}
		return nil
	}
	for _, in := range instances {
		set := find(sets, "id", in.Text("applied_content_set_id"))
		group := find(groups, "id", find(members, "instance_id", in.Text("id")).Text("group_id"))
		add(in.Text("path"), in.Text("name"), set.Text("game_version"), set.Text("loader"), set.Text("loader_version"), group.Text("name"), in, 0)
	}
	return list, nil
}
