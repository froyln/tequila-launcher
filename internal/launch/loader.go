package launch

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// setup is what installers need to do their work.
type setup struct {
	java, client string
}

// installLoader returns what a mod loader adds to a version, and the loader's
// own version. The first time it downloads and installs it.
func installLoader(ctx context.Context, d core.Dir, in core.Instance, s setup, p *Progress) (version, string, error) {
	switch in.Loader {
	case core.LiteLoader:
		return liteLoader(in.GameVersion)
	case core.Rift:
		return rift(in.GameVersion)
	}
	if err := Supports(in.Loader, in.GameVersion); err != nil {
		return version{}, "", err
	}
	number := in.LoaderVersion
	if number == "" {
		p.Begin(lang.T("Choosing the version of %s", in.Loader.String()), 0)
		var err error
		if _, number, err = LoaderVersions(ctx, in.Loader, in.GameVersion); err != nil {
			return version{}, "", err
		}
	}
	number, err := fullNumber(ctx, in.Loader, in.GameVersion, number)
	if err != nil {
		return version{}, "", err
	}
	name := fmt.Sprintf("%s-%s-%s", in.Loader, in.GameVersion, number)
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		return version{}, "", errBroken
	}
	saved := filepath.Join(versions(d), name, name+".json")
	var have installed
	if err := core.ReadJSON(saved, &have); err == nil && have.complete(d) && !repairs(ctx) {
		return have.Version, number, nil
	}
	switch in.Loader {
	case core.Fabric, core.Quilt, core.LegacyFabric, core.Ornithe, core.Babric:
		err = web.JSON(ctx, fmt.Sprintf("%s%s/%s/profile/json", metaOf[in.Loader], url.PathEscape(in.GameVersion), url.PathEscape(number)), &have.Version)
		if err == nil && in.Loader == core.Ornithe {
			err = addOrnithe(ctx, &have.Version, in.GameVersion)
		}
		if in.Loader == core.Babric { // it repeats those of the game
			have.Version.Arguments.Game, have.Version.Arguments.JVM = nil, nil
		}
	default:
		have, err = runInstaller(ctx, d, in.Loader, in.GameVersion, number, s, p)
	}
	if err != nil {
		return version{}, "", err
	}
	if have.Version.MainClass == "" {
		return version{}, "", errBroken
	}
	for _, name := range have.Made {
		if err := flush(filepath.Join(libraries(d), name)); err != nil {
			return version{}, "", err
		}
	}
	return have.Version, number, core.WriteJSON(saved, have)
}

// flush makes sure that a file is on the disk, as those that installers make
// are never looked into again.
func flush(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// installed is a mod loader that is ready for use.
type installed struct {
	Version version `json:"version"`
	// Made lists the files its installer made, below the libraries folder.
	Made []string `json:"made,omitempty"`
}

func (i installed) complete(d core.Dir) bool {
	for _, name := range i.Made {
		if !filepath.IsLocal(name) || !(file{path: filepath.Join(libraries(d), name)}).there() {
			return false
		}
	}
	return i.Version.MainClass != ""
}

const (
	ornitheMeta  = "https://meta.ornithemc.net/v3/versions/"
	ornitheMaven = "https://maven.ornithemc.net/"
)

// addOrnithe adds what Ornithe's own installer adds to the loader: newer
// libraries than the game has, which mods count on, and Flap. Ornithe has
// changed its names for the code of the game once, and Flap translates mods
// that were made for the old ones, such as Litematica.
func addOrnithe(ctx context.Context, v *version, game string) error {
	var newer []library
	if err := web.JSON(ctx, ornitheMeta+"libraries/"+url.PathEscape(game), &newer); err != nil {
		return err
	}
	var flap struct {
		Version string `json:"version"`
	}
	if err := web.JSON(ctx, ornitheMaven+"api/maven/latest/version/releases/net/ornithemc/flap", &flap); err != nil {
		return err
	}
	l := library{Name: "net.ornithemc:flap:" + flap.Version, URL: ornitheMaven + "releases/"}
	name, err := mavenPath(l.Name)
	if err != nil {
		return err
	}
	v.Libraries = append(append(v.Libraries, newer...), l)
	v.Arguments.JVM = append(v.Arguments.JVM, argument{Value: []string{"-javaagent:${library_directory}/" + name}})
	return nil
}

// metaOf has the addresses to which the version of the game is added.
var metaOf = map[core.Loader]string{
	core.LegacyFabric: "https://meta.legacyfabric.net/v2/versions/loader/",
	core.Fabric:       "https://meta.fabricmc.net/v2/versions/loader/",
	core.Babric:       "https://meta.babric.glass-launcher.net/v2/versions/loader/",
	core.Quilt:        "https://meta.quiltmc.org/v3/versions/loader/",
	core.Ornithe:      ornitheMeta + "fabric-loader/",
}

const (
	forgeMaven    = "https://maven.minecraftforge.net/"
	neoForgeMaven = "https://maven.neoforged.net/releases/"
	cleanMaven    = "https://repo.cleanroommc.com/"
)

// LoaderVersions lists the versions of a loader for one of Minecraft, newest
// first, and tells which is the best.
func LoaderVersions(ctx context.Context, l core.Loader, game string) (list []string, best string, err error) {
	if err := Supports(l, game); err != nil {
		return nil, "", err
	}
	switch l {
	case core.Fabric, core.Quilt, core.LegacyFabric, core.Ornithe, core.Babric:
		if l == core.Ornithe { // it lists loaders for any version, but not names for its code
			var names []struct{}
			if err := web.JSON(ctx, ornitheMeta+"intermediary/"+url.PathEscape(game), &names); err != nil {
				return nil, "", err
			}
			if len(names) == 0 {
				break
			}
		}
		var found []struct {
			Loader struct {
				Version string `json:"version"`
			} `json:"loader"`
		}
		err := web.JSON(ctx, metaOf[l]+url.PathEscape(game), &found)
		var status *web.StatusError
		if errors.As(err, &status) && (status.Code == 400 || status.Code == 404) {
			err = nil // their way to say that there is none
		}
		if err != nil {
			return nil, "", err
		}
		for _, f := range found {
			list = append(list, f.Loader.Version)
		}
	case core.NeoForge:
		artifact, prefix := neoForgeFor(game)
		if list, err = neoForges(ctx, artifact); err != nil {
			return nil, "", err
		}
		list = startingWith(list, prefix)
		newestFirst(list)
	case core.Cleanroom:
		var found struct {
			Versions []string `json:"versions"`
		}
		if err := web.JSON(ctx, cleanMaven+"api/maven/versions/releases/com/cleanroommc/cleanroom", &found); err != nil {
			return nil, "", err
		}
		list = slices.DeleteFunc(found.Versions, func(v string) bool { return compare(v, firstCleanroom) < 0 })
		newestFirst(list)
		if len(list) > 0 { // nearly all are called alpha, so that says nothing
			return list, list[0], nil
		}
	case core.Forge:
		if list, err = forges(ctx, game+"-"); err != nil {
			return nil, "", err
		}
		newestFirst(list)
		// The version that Forge recommends is safer than the newest one.
		var chosen struct {
			Promos map[string]string `json:"promos"`
		}
		if err := web.JSON(ctx, "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json", &chosen); err == nil {
			if v := chosen.Promos[game+"-recommended"]; v != "" {
				// Some have the version of Minecraft at the end once more.
				for _, full := range []string{game + "-" + v, game + "-" + v + "-" + game} {
					if slices.Contains(list, full) {
						return list, full, nil
					}
				}
			}
		}
	}
	if best = highest(list); best == "" {
		return nil, "", fmt.Errorf(lang.T("there is no %s for Minecraft %s yet. Choose another version or mod loader"), l, game)
	}
	return list, best, nil
}

// Games asks the site of a loader which versions of Minecraft it is made for.
func Games(ctx context.Context, l core.Loader) (has func(game string) bool, err error) {
	switch l {
	case core.Fabric, core.Quilt, core.LegacyFabric, core.Ornithe:
		base, _, _ := strings.Cut(metaOf[l], "/versions/")
		var found []struct {
			Version string `json:"version"`
		}
		if err := web.JSON(ctx, base+"/versions/game", &found); err != nil {
			return nil, err
		}
		games := map[string]bool{}
		for _, f := range found {
			games[f.Version] = true
		}
		return func(game string) bool { return games[game] }, nil
	case core.NeoForge:
		list, err := neoForges(ctx, "neoforge")
		if err != nil {
			return nil, err
		}
		return func(game string) bool {
			artifact, prefix := neoForgeFor(game)
			return artifact == "forge" || len(startingWith(list, prefix)) > 0
		}, nil
	case core.Forge:
		list, err := forges(ctx, "")
		if err != nil {
			return nil, err
		}
		return func(game string) bool {
			// Those before have no installer.
			return content.CompareGames(game, "1.5.2") >= 0 && len(startingWith(list, game+"-")) > 0
		}, nil
	}
	return func(game string) bool { return Supports(l, game) == nil }, nil
}

// firstCleanroom is the first version whose installer describes the whole game.
const firstCleanroom = "0.7"

func newestFirst(list []string) {
	slices.SortStableFunc(list, func(a, b string) int { return compare(b, a) })
}

// ShortNumber leaves the version of Minecraft out of a loader's version. Forge
// and early NeoForge have it in theirs, and modpacks do not.
func ShortNumber(game, number string) string {
	return strings.TrimSuffix(strings.TrimPrefix(number, game+"-"), "-"+game)
}

// neoForges lists all versions of NeoForge under one of its two names.
func neoForges(ctx context.Context, artifact string) ([]string, error) {
	var found struct {
		Versions []string `json:"versions"`
	}
	err := web.JSON(ctx, "https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/"+artifact, &found)
	return found.Versions, err
}

// forges lists the versions of Forge whose full names, which start with the
// version of the game, begin with a text.
func forges(ctx context.Context, prefix string) ([]string, error) {
	data, err := web.Get(ctx, forgeMaven+"net/minecraftforge/forge/maven-metadata.xml", 8<<20)
	if err != nil {
		return nil, err
	}
	var found struct {
		Versions []string `xml:"versioning>versions>version"`
	}
	if err := xml.Unmarshal(data, &found); err != nil {
		return nil, err
	}
	return startingWith(found.Versions, prefix), nil
}

// fullNumber completes the short versions of Forge and early NeoForge that
// modpacks give, such as 47.2.0 for 1.20.1-47.2.0.
func fullNumber(ctx context.Context, l core.Loader, game, number string) (string, error) {
	if strings.HasPrefix(number, game+"-") {
		return number, nil
	}
	switch full := game + "-" + number; {
	case l == core.NeoForge && game == "1.20.1":
		return full, nil
	case l == core.Forge:
		list, err := forges(ctx, game+"-")
		if err != nil {
			return "", err
		}
		// Some have the version of Minecraft at the end once more.
		if again := full + "-" + game; !slices.Contains(list, full) && slices.Contains(list, again) {
			return again, nil
		}
		return full, nil
	}
	return number, nil
}

// neoForgeFor returns the name NeoForge has for a version of Minecraft, and how
// its own versions begin. They leave out the "1." that Minecraft once had.
func neoForgeFor(game string) (artifact, prefix string) {
	if game == "1.20.1" { // from before it had a name of its own
		return "forge", "1.20.1-"
	}
	short, old := strings.CutPrefix(game, "1.")
	parts := 3
	if old {
		parts = 2
	}
	for strings.Count(short, ".") < parts-1 {
		short += ".0"
	}
	return "neoforge", short + "."
}

func startingWith(list []string, prefix string) (some []string) {
	for _, v := range list {
		if strings.HasPrefix(v, prefix) {
			some = append(some, v)
		}
	}
	return some
}

// highest returns the highest finished version, or else the highest beta.
func highest(list []string) (best string) {
	early := func(v string) bool { return strings.Contains(v, "beta") || strings.Contains(v, "alpha") }
	for _, v := range list {
		if best == "" || early(best) && !early(v) || early(best) == early(v) && compare(v, best) > 0 {
			best = v
		}
	}
	return best
}

// compare orders versions by the numbers in them.
func compare(a, b string) int {
	numbers := func(s string) (list []int) {
		for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r < '0' || r > '9' }) {
			n, _ := strconv.Atoi(f) // too large a number counts as zero
			list = append(list, n)
		}
		return list
	}
	x, y := numbers(a), numbers(b)
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return x[i] - y[i]
		}
	}
	return len(x) - len(y)
}
