package ui

import (
	"io"
	"log"
	"os"
	"slices"
	"unicode"

	"gioui.org/font"
	"gioui.org/text"
	typeface "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/language"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// systemFace is a font of the system.
type systemFace struct{ face *typeface.Face }

func (f systemFace) Face() *typeface.Face { return f.face }

// need gets fonts of the system for letters that Barlow lacks, such as Chinese
// ones. Gio could do that by itself, but keeps two weights of such a font in
// memory, and each is some 20 MB. Only one is enough here.
func (t *theme) need(s string) {
	code := lang.Code()
	if t.code != code { // languages share letters, but want them drawn differently
		t.code, t.letters = code, map[rune]bool{}
		if len(t.faces) > t.own {
			t.faces = t.faces[:t.own:t.own]
			t.shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(t.faces))
		}
	}
	if t.searching {
		return
	}
	var missing []rune
	for _, r := range s {
		if r < 0x7f || t.letters[r] || unicode.IsControl(r) || unicode.IsSpace(r) {
			continue
		}
		if slices.ContainsFunc(t.faces, func(f font.FontFace) bool { return has(f.Face.Face(), r) }) {
			t.letters[r] = true
			continue
		}
		missing = append(missing, r)
	}
	if len(missing) == 0 {
		return
	}
	add := func(found []*typeface.Face) {
		t.searching = false
		if t.code != code {
			return
		}
		for _, r := range missing {
			t.letters[r] = true // or no font has it
		}
		if len(found) == 0 {
			return
		}
		for _, f := range found {
			// Text of any weight finds it, as weights are matched first.
			for _, w := range []font.Weight{regular, medium} {
				t.faces = append(t.faces, font.FontFace{Font: font.Font{Typeface: "System", Weight: w}, Face: systemFace{f}})
			}
		}
		t.shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(t.faces))
	}
	// The language of the interface cannot wait, as nothing could be read.
	if t.async == nil || families[code] != nil && len(t.faces) == t.own {
		add(search(code, missing))
		return
	}
	t.searching = true
	t.async(func() func() {
		found := search(code, missing)
		return func() { add(found) }
	})
}

// families are the fonts to prefer. Chinese and Japanese share many characters
// but draw them differently.
var families = map[string][]string{
	"zh": {"Noto Sans CJK SC", "Noto Sans SC", "Source Han Sans SC", "Microsoft YaHei", "PingFang SC"},
	"ja": {"Noto Sans CJK JP", "Noto Sans JP", "Source Han Sans JP", "Yu Gothic UI", "Meiryo", "Hiragino Sans"},
}

// search finds fonts of the system that have the letters.
func search(code string, letters []rune) (found []*typeface.Face) {
	fonts := fontscan.NewFontMap(log.New(io.Discard, "", 0))
	cache, _ := os.UserCacheDir()
	if err := fonts.UseSystemFonts(cache); err != nil {
		return nil
	}
	fonts.SetQuery(fontscan.Query{Families: append(slices.Clone(families[code]), fontscan.SansSerif)})
	for _, r := range letters {
		if slices.ContainsFunc(found, func(f *typeface.Face) bool { return has(f, r) }) {
			continue
		}
		fonts.SetScript(language.LookupScript(r))
		if f := fonts.ResolveFace(r); f != nil && has(f, r) {
			found = append(found, f)
		}
	}
	if families[code] == nil {
		return fewest(found, letters)
	}
	return found
}

// fewest leaves out fonts whose letters the others have too. Japanese fonts have
// only some of the Chinese letters, so one of them can be found before the font
// that has all, and both would be mixed in one word.
func fewest(fonts []*typeface.Face, letters []rune) []*typeface.Face {
	for i := 0; i < len(fonts); {
		rest := slices.Delete(slices.Clone(fonts), i, i+1)
		if slices.ContainsFunc(letters, func(r rune) bool {
			return has(fonts[i], r) && !slices.ContainsFunc(rest, func(f *typeface.Face) bool { return has(f, r) })
		}) {
			i++
		} else {
			fonts = rest
		}
	}
	return fonts
}

func has(f *typeface.Face, r rune) bool {
	_, ok := f.NominalGlyph(r)
	return ok
}
