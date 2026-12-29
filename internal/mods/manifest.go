package mods

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
)

// manifest is what a file with mods tells about itself.
type manifest struct {
	loaders []string  // names of those it has a description for
	mods    []modInfo // for the loader of the instance
	inside  []modInfo // in files within the file
}

type modInfo struct {
	id, name, version string
	also              []string // other mods that it stands in for
	needs             []modNeed
}

// modNeed is what a mod says about another one.
type modNeed struct {
	id     string
	want   []string // ranges, of which one has to fit. None allows all
	maven  bool     // they are written like those of Forge
	breaks bool     // it does not work with these versions
	free   bool     // it may be missing
}

func (n modNeed) fits(version string) answer {
	if len(n.want) == 0 {
		return yes
	}
	var list []answer
	for _, w := range n.want {
		if n.maven {
			list = append(list, inMaven(w, version))
		} else {
			list = append(list, inFabric(w, version))
		}
	}
	return either(list)
}

const (
	fabricFile   = "fabric.mod.json"
	quiltFile    = "quilt.mod.json"
	forgeFile    = "META-INF/mods.toml"
	neoFile      = "META-INF/neoforge.mods.toml"
	oldForgeFile = "mcmod.info"
	riftFile     = "riftmod.json"

	maxManifest = 4 << 20
	maxInside   = 64 << 20
)

// readManifest reads the first of the descriptions that is there, and those of
// the files inside.
func readManifest(z *zip.Reader, wanted []string, depth int) manifest {
	var m manifest
	files := map[string]*zip.File{}
	for _, f := range z.File {
		files[f.Name] = f
	}
	for _, d := range [][2]string{{fabricFile, "Fabric"}, {quiltFile, "Quilt"}, {forgeFile, "Forge"}, {neoFile, "NeoForge"}, {oldForgeFile, "Forge"}, {riftFile, "Rift"}} {
		if files[d[0]] != nil && !slices.Contains(m.loaders, d[1]) {
			m.loaders = append(m.loaders, d[1])
		}
	}
	var within []string
	for _, name := range wanted {
		if files[name] == nil {
			continue
		}
		data := readPart(files[name], maxManifest)
		switch name {
		case fabricFile, riftFile: // Rift's has the same names for what there is
			m.mods, within = readFabric(data)
		case quiltFile:
			m.mods, within = readQuilt(data)
		case oldForgeFile:
			m.mods = readOldForge(data)
		default:
			m.mods = readForge(data)
			for i := range m.mods {
				if strings.Contains(m.mods[i].version, "${") {
					m.mods[i].version = jarVersion(readPart(files["META-INF/MANIFEST.MF"], maxManifest))
				}
			}
		}
		break
	}
	for name := range files {
		if strings.HasPrefix(name, "META-INF/jarjar/") && path.Ext(name) == ".jar" {
			within = append(within, name)
		}
	}
	if depth > 0 {
		for _, name := range within {
			data := readPart(files[name], maxInside)
			if inner, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
				in := readManifest(inner, wanted, depth-1)
				m.inside = append(append(m.inside, in.mods...), in.inside...)
			}
		}
	}
	return m
}

// readPart returns a file of an archive, or nothing if it is missing, damaged
// or larger than such a file can be.
func readPart(f *zip.File, most int64) []byte {
	if f == nil || f.UncompressedSize64 > uint64(most) {
		return nil
	}
	r, err := f.Open()
	if err != nil {
		return nil
	}
	defer r.Close()
	data := make([]byte, f.UncompressedSize64)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil
	}
	return data
}

// lenient decodes JSON as mods have it: with line breaks inside of strings,
// which the loaders accept.
func lenient(data []byte, v any) bool {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	data = bytes.Map(func(r rune) rune {
		if r < ' ' {
			return ' '
		}
		return r
	}, data)
	return json.Unmarshal(data, v) == nil
}

// texts is a string or a list of them. Anything else leaves it empty.
type texts []string

func (t *texts) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*t = texts{one}
		return nil
	}
	var many []string
	if json.Unmarshal(data, &many) == nil {
		*t = many
	}
	return nil
}

func readFabric(data []byte) (list []modInfo, within []string) {
	var f struct {
		ID, Name, Version, Environment string
		Provides                       texts
		Depends, Breaks                map[string]texts
		Jars                           []struct{ File string }
	}
	if !lenient(data, &f) || f.ID == "" || f.Environment == "server" { // which the game does not load
		return nil, nil
	}
	m := modInfo{id: f.ID, name: f.Name, version: f.Version, also: f.Provides}
	for id, want := range f.Depends {
		m.needs = append(m.needs, modNeed{id: id, want: want})
	}
	for id, want := range f.Breaks {
		m.needs = append(m.needs, modNeed{id: id, want: want, breaks: true})
	}
	for _, j := range f.Jars {
		within = append(within, j.File)
	}
	return []modInfo{m}, within
}

func readQuilt(data []byte) (list []modInfo, within []string) {
	type entry struct {
		ID       string
		Versions texts
		Optional bool
		Unless   json.RawMessage
	}
	// An entry can be a name, an object, or a list of which one is enough. The
	// last is rare and left out.
	read := func(raw []json.RawMessage) (list []entry) {
		for _, r := range raw {
			var e entry
			if json.Unmarshal(r, &e.ID) == nil || json.Unmarshal(r, &e) == nil && len(e.Unless) == 0 {
				_, after, found := strings.Cut(e.ID, ":") // the group in front does not matter
				if found {
					e.ID = after
				}
				if e.ID != "" {
					list = append(list, e)
				}
			}
		}
		return list
	}
	var f struct {
		Loader struct {
			ID, Version               string
			Metadata                  struct{ Name string }
			Provides, Depends, Breaks []json.RawMessage
			Jars                      []string
		} `json:"quilt_loader"`
	}
	if !lenient(data, &f) || f.Loader.ID == "" {
		return nil, nil
	}
	m := modInfo{id: f.Loader.ID, name: f.Loader.Metadata.Name, version: f.Loader.Version}
	for _, e := range read(f.Loader.Provides) {
		m.also = append(m.also, e.ID)
	}
	for _, e := range read(f.Loader.Depends) {
		m.needs = append(m.needs, modNeed{id: e.ID, want: e.Versions, free: e.Optional})
	}
	for _, e := range read(f.Loader.Breaks) {
		m.needs = append(m.needs, modNeed{id: e.ID, want: e.Versions, breaks: true})
	}
	return []modInfo{m}, f.Loader.Jars
}

// readOldForge reads the description that Forge had up to Minecraft 1.12. What
// mods need is in their code instead.
func readOldForge(data []byte) (list []modInfo) {
	type entry struct{ ModID, Name, Version string }
	var entries []entry
	if !lenient(data, &entries) {
		var f struct{ ModList []entry }
		if !lenient(data, &f) {
			return nil
		}
		entries = f.ModList
	}
	for _, e := range entries {
		if e.ModID != "" && e.ModID != "examplemod" { // many authors forget to change it
			list = append(list, modInfo{id: e.ModID, name: e.Name, version: e.Version})
		}
	}
	return list
}

func readForge(data []byte) (list []modInfo) {
	tables := readTOML(string(data))
	for _, t := range tables {
		if t.name == "mods" && t.values["modId"] != "" {
			list = append(list, modInfo{id: t.values["modId"], name: t.values["displayName"], version: t.values["version"]})
		}
	}
	for _, t := range tables {
		of, found := strings.CutPrefix(t.name, "dependencies.")
		i := slices.IndexFunc(list, func(m modInfo) bool { return m.id == of })
		if !found || i < 0 || t.values["modId"] == "" || strings.EqualFold(t.values["side"], "SERVER") {
			continue
		}
		n := modNeed{id: t.values["modId"], maven: true}
		if w := t.values["versionRange"]; w != "" && w != "*" {
			n.want = []string{w}
		}
		switch strings.ToLower(t.values["type"]) {
		case "optional":
			n.free = true
		case "incompatible":
			n.breaks = true
		case "discouraged":
			continue
		case "":
			n.free = t.values["mandatory"] != "true"
		}
		list[i].needs = append(list[i].needs, n)
	}
	return list
}

// jarVersion is the version in the general description of a jar.
func jarVersion(data []byte) string {
	for line := range strings.Lines(string(data)) {
		if v, ok := strings.CutPrefix(line, "Implementation-Version:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

type tomlTable struct {
	name   string // with dots
	values map[string]string
}

// readTOML reads the tables of a file and their plain values, which is all that
// Forge's descriptions need. It ends where it does not understand the file.
func readTOML(s string) (tables []tomlTable) {
	s = strings.TrimPrefix(s, "\ufeff")
	now := tomlTable{"", map[string]string{}}
	defer func() { tables = append(tables, now) }()
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		switch {
		case s == "":
			return
		case s[0] == '#':
			_, s, _ = strings.Cut(s, "\n")
		case s[0] == '[':
			line, rest, _ := strings.Cut(s, "\n")
			line, _, _ = strings.Cut(line, "#")
			s = rest
			tables = append(tables, now)
			var parts []string
			for _, p := range strings.Split(strings.Trim(line, "[] \t\r"), ".") {
				parts = append(parts, strings.Trim(p, " \t\"'"))
			}
			now = tomlTable{strings.Join(parts, "."), map[string]string{}}
		default:
			key, rest, ok := strings.Cut(s, "=")
			if !ok || strings.Contains(key, "\n") {
				return
			}
			value, rest, ok := tomlValue(strings.TrimLeft(rest, " \t"))
			if !ok {
				return
			}
			now.values[strings.Trim(key, " \t\"'")], s = value, rest
		}
	}
}

// tomlValue reads a value. Lists and tables within a line come out empty.
func tomlValue(s string) (value, rest string, ok bool) {
	for _, quote := range []string{`"""`, `'''`, `"`, `'`} {
		after, found := strings.CutPrefix(s, quote)
		if !found {
			continue
		}
		for i := 0; i < len(after); i++ {
			switch {
			case after[i] == '\\' && quote[0] == '"':
				i++
			case strings.HasPrefix(after[i:], quote):
				value = after[:i]
				if plain, err := strconv.Unquote(`"` + value + `"`); err == nil && quote == `"` {
					value = plain
				}
				return value, after[i+len(quote):], true
			case after[i] == '\n' && len(quote) == 1:
				return "", "", false
			}
		}
		return "", "", false
	}
	if s != "" && (s[0] == '[' || s[0] == '{') {
		depth := 0
		for i := 0; i < len(s); i++ {
			switch s[i] {
			case '"', '\'':
				_, after, ok := tomlValue(s[i:])
				if !ok {
					return "", "", false
				}
				i = len(s) - len(after) - 1
			case '[', '{':
				depth++
			case ']', '}':
				if depth--; depth == 0 {
					return "", s[i+1:], true
				}
			}
		}
		return "", "", false
	}
	end := strings.IndexAny(s, "#\r\n")
	if end < 0 {
		end = len(s)
	}
	return strings.TrimSpace(s[:end]), s[end:], true
}

func (m modInfo) title() string { return cmp.Or(m.name, m.id) }
