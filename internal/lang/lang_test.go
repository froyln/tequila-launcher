package lang

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
)

// tables are the variables that hold texts to be translated where they are
// shown. Identifiers in them start with a small letter.
var tables = []string{"accents", "shades", "sectionNames", "panelParts", "tabs", "kindNames", "sortNames", "orderNames", "shotOrderNames", "about", "long", "All", "signs", "broken", "newJava"}

// categories are those of Modrinth, as the launcher writes them. CurseForge's
// stay in English.
const categories = "Categories|Resolutions|Features|Performance impact|" +
	"Adventure|Atmosphere|Audio|Blocks|Bloom|Cartoon|Challenging|Colored lighting|Combat|Core shaders|Cursed|Decoration|Economy|Entities|Environment|" +
	"Equipment|Fantasy|Foliage|Fonts|Food|Game mechanics|Gui|High|Items|Kitchen sink|Library|Lightweight|Locale|Low|Magic|Management|Medium|Minigame|" +
	"Mobs|Modded|Models|Multiplayer|Optimization|Path tracing|Pbr|Potato|Quests|Realistic|Reflections|Screenshot|Semi realistic|Shadows|Simplistic|" +
	"Social|Storage|Technology|Themed|Transportation|Tweaks|Utility|Vanilla like|Worldgen"

// used finds all texts in the source of the launcher.
func used(t *testing.T) map[string]string {
	keys := map[string]string{}
	for _, c := range strings.Split(categories, "|") {
		keys[c] = "Modrinth"
	}
	err := filepath.WalkDir("..", func(path string, e fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		text := func(e ast.Expr) (string, bool) {
			l, ok := e.(*ast.BasicLit)
			if !ok || l.Kind != token.STRING {
				return "", false
			}
			s, err := strconv.Unquote(l.Value)
			return s, err == nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				if slices.ContainsFunc(n.Names, func(i *ast.Ident) bool { return slices.Contains(tables, i.Name) }) {
					ast.Inspect(n, func(n ast.Node) bool {
						if c, ok := n.(*ast.CallExpr); ok { // not the patterns of crash.go
							if f, ok := c.Fun.(*ast.SelectorExpr); ok && f.Sel.Name == "MustCompile" {
								return false
							}
						}
						if e, ok := n.(ast.Expr); ok {
							if s, ok := text(e); ok && s != "" && (unicode.IsUpper(rune(s[0])) || strings.HasPrefix(s, "%s ")) {
								keys[s] = path
							}
						}
						return true
					})
				}
			case *ast.CallExpr:
				f, ok := n.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if p, ok := f.X.(*ast.Ident); !ok || p.Name != "lang" {
					return true
				}
				switch f.Sel.Name {
				case "T", "Error":
					if s, ok := text(n.Args[0]); ok {
						keys[s] = path
					}
				case "Date":
					if s, ok := text(n.Args[1]); ok {
						keys[s] = path
					}
				case "Plural":
					if s, ok := text(n.Args[1]); ok {
						keys["No "+s+"s"], keys["1 "+s], keys["%d "+s+"s"] = path, path, path
					} else {
						t.Errorf("%s: the noun of a plural has to be written out", path)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range long {
		keys[m[:3]+"."] = "lang.go"
	}
	return keys
}

var verb = regexp.MustCompile(`%(\[\d+\])?[-+#0-9.]*[a-zA-Z%]`)

// verbs lists what a format puts in, in the order of the values.
func verbs(s string) []string {
	var list []string
	for _, v := range verb.FindAllString(s, -1) {
		if v == "%%" {
			continue
		}
		at := len(list) + 1
		if i := strings.Index(v, "]"); i > 0 {
			at, _ = strconv.Atoi(v[2:i])
			v = "%" + v[i+1:]
		}
		for len(list) < at {
			list = append(list, "")
		}
		list[at-1] = v
	}
	return list
}

// Every language has every text, with the same values in it, and nothing else.
func TestComplete(t *testing.T) {
	keys := used(t)
	if path := os.Getenv("TEQUILA_TEXTS"); path != "" { // for translators
		list := []string{}
		for k := range keys {
			list = append(list, k)
		}
		slices.SortFunc(list, func(a, b string) int {
			if c := strings.Compare(keys[a], keys[b]); c != 0 {
				return c
			}
			return strings.Compare(a, b)
		})
		data, _ := json.MarshalIndent(list, "", "\t")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range Languages[1:] {
		data, err := files.ReadFile(l[0] + ".json")
		var texts map[string]string
		if err == nil {
			err = json.Unmarshal(data, &texts)
		}
		if err != nil {
			t.Fatal(l[0], err)
		}
		for k, path := range keys {
			switch s := texts[k]; {
			case s == "":
				t.Errorf("%s lacks %q of %s", l[0], k, path)
			case !slices.Equal(verbs(s), verbs(k)):
				t.Errorf("%s has other values in %q", l[0], s)
			}
		}
		for k := range texts {
			if keys[k] == "" {
				t.Errorf("%s has %q, which nothing uses", l[0], k)
			}
		}
	}
}

func TestUse(t *testing.T) {
	defer Use("en")
	for locale, want := range map[string]string{"es_MX.UTF-8": "es", "pt-BR": "pt", "zh_CN": "zh", "ja": "ja", "C": "en", "": "en", "de_DE": "en", "est_EE": "en"} {
		if got := Match(locale); got != want {
			t.Errorf("Match(%q) = %q, want %q", locale, got, want)
		}
	}
	early := Error("the file cannot be opened")
	day := time.Date(2026, 3, 9, 15, 4, 0, 0, time.UTC)
	for code, want := range map[string][4]string{
		"en": {"No worlds", "2 worlds", "9 Mar 2026", "March 2026"},
		"es": {"Ningún mundo", "2 mundos", "9 mar 2026", "marzo de 2026"},
		"pt": {"Nenhum mundo", "2 mundos", "9 mar 2026", "março de 2026"},
		"zh": {"没有世界", "2 个世界", "2026年3月9日", "2026年3月"},
		"ja": {"ワールドなし", "ワールド 2 個", "2026年3月9日", "2026年3月"},
	} {
		Use(code)
		if got := [4]string{Plural(0, "world"), Plural(2, "world"), Date(day, "2 Jan 2006"), Date(day, "January 2006")}; got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
		if (early.Error() == string(early)) != (code == "en") {
			t.Errorf("%s: %q", code, early)
		}
	}
	if Use("xx"); Code() != "en" || T("Play") != "Play" {
		t.Error("an unknown language is not English")
	}
}
