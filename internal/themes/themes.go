// Package themes reads looks for the launcher that other people have made. A
// theme is only data: a file with colours and shapes, and at most one picture.
// It can never run anything, so the worst that a theme can be is ugly.
package themes

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // kinds of pictures a theme can have
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	_ "golang.org/x/image/webp"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// Format is the newest version of theme.json that this launcher reads.
const Format = 1

// Limits on what a theme may hold.
const (
	maxText    = 64 << 10
	maxPicture = 4 << 20
	maxSide    = 4096
	// MaxFile is the most that a theme in one file can have.
	MaxFile = maxPicture + maxText + 64<<10
)

// Color is written as "#rrggbb".
type Color color.NRGBA

func (c *Color) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	var v uint32
	if !hexColor.MatchString(s) {
		return errors.New(lang.T("%s is not a colour such as #ffbe3b", fmt.Sprintf("%.20q", s)))
	}
	_, _ = fmt.Sscanf(s[1:], "%x", &v) // it was checked above
	*c = Color{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
	return nil
}

func (c Color) MarshalJSON() ([]byte, error) {
	return json.Marshal(fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B))
}

// Colors are all that the interface is painted with.
type Colors struct {
	Window   Color `json:"window"`   // behind everything
	Panel    Color `json:"panel"`    // cards and side bars
	Field    Color `json:"field"`    // text fields and quiet surfaces on a panel
	Button   Color `json:"button"`   // ordinary buttons and the chosen option
	Dialog   Color `json:"dialog"`   // dialogs and menus
	Shade    Color `json:"shade"`    // laid over pictures that have text on them
	Text     Color `json:"text"`     // names and titles
	Muted    Color `json:"muted"`    // secondary text and icons
	Accent   Color `json:"accent"`   // the main button and what is selected
	OnAccent Color `json:"onAccent"` // text on the accent
	Danger   Color `json:"danger"`   // buttons that remove something
	Error    Color `json:"error"`    // text about problems
}

// Background is a picture behind all pages.
type Background struct {
	Picture string `json:"picture"` // a file beside theme.json
	// Tile repeats the picture instead of filling the window with it, and Scale
	// enlarges each of its pixels that many times, which stay sharp.
	Tile  bool `json:"tile,omitempty"`
	Scale int  `json:"scale,omitempty"`
	// Dim is how much of the window's colour lies over it, from 0 to 1.
	Dim float32 `json:"dim,omitempty"`
}

// Layout is where the theme would like things. The user can change it after.
// What is empty stays as it is.
type Layout struct {
	Design string `json:"design,omitempty"`
	Tabs   string `json:"tabs,omitempty"`
	Tiles  string `json:"tiles,omitempty"`
	Panel  string `json:"panel,omitempty"`
}

// Theme is a look for the launcher.
type Theme struct {
	Format      int    `json:"format"`
	ID          string `json:"id"` // also the name of its folder
	Name        string `json:"name"`
	Author      string `json:"author"`
	Description string `json:"description,omitempty"`
	Version     int    `json:"version"` // counts up with each change

	Colors Colors `json:"colors"`
	// Corners are how round things are, in dp: 0 is square.
	Corners struct {
		Controls float32 `json:"controls"`
		Cards    float32 `json:"cards"`
	} `json:"corners"`
	// Buttons is "flat", "raised" with a light and a dark edge, or "outline".
	Buttons string `json:"buttons"`
	// Font is one of Fonts, which come with the launcher.
	Font string `json:"font"`
	// Opacity is that of panels over a background picture, from 0.5 to 1.
	Opacity    float32     `json:"opacity"`
	Background *Background `json:"background,omitempty"`
	Layout     Layout      `json:"layout,omitzero"`
}

var (
	// Fonts are those a theme can choose from.
	Fonts   = []string{"barlow", "mono", "pixel"}
	buttons = []string{"flat", "raised", "outline"}

	validID  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	pictures = []string{"background.png", "background.jpg", "background.webp"}
	// reserved are names that Windows does not allow for folders.
	reserved = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)
)

const file = "theme.json"

// Parse reads theme.json and checks everything in it.
func Parse(data []byte) (Theme, error) {
	var t Theme
	if len(data) > maxText {
		return t, errors.New(lang.T("the theme is too large"))
	}
	var named struct {
		Format int                        `json:"format"`
		Colors map[string]json.RawMessage `json:"colors"`
	}
	if err := json.Unmarshal(data, &named); err != nil {
		return t, fmt.Errorf(lang.T("the theme cannot be read: %w"), err)
	}
	if named.Format > Format {
		return t, errors.New(lang.T("the theme needs a newer version of Tequila"))
	}
	for _, name := range colorNames() { // or what was forgotten would be black
		if _, ok := named.Colors[name]; !ok {
			return t, errors.New(lang.T("the theme has no colour for %s", name))
		}
	}
	t.Opacity, t.Buttons, t.Font = 1, "flat", "barlow"
	t.Corners.Controls, t.Corners.Cards = 8, 12
	if err := json.Unmarshal(data, &t); err != nil {
		return t, fmt.Errorf(lang.T("the theme cannot be read: %w"), err)
	}
	return t, t.check()
}

func colorNames() []string {
	return []string{"window", "panel", "field", "button", "dialog", "shade", "text", "muted", "accent", "onAccent", "danger", "error"}
}

// Valid reports whether an ID can be the name of a folder everywhere.
func Valid(id string) bool {
	return len(id) <= 40 && validID.MatchString(id) && !reserved.MatchString(id)
}

func (t *Theme) check() error {
	t.Name, t.Author, t.Description = tidy(t.Name, 40), tidy(t.Author, 40), tidy(t.Description, 200)
	wrong := func(what string) error { return errors.New(lang.T("the theme has a wrong value for %s", what)) }
	in := func(v, least, most float32) bool { return v >= least && v <= most } // false for NaN
	allowed := func(v string, all ...string) bool { return v == "" || slices.Contains(all, v) }
	l := t.Layout
	switch {
	case t.Format < 1:
		return wrong("format")
	case !Valid(t.ID):
		return wrong("id")
	case t.Name == "":
		return wrong("name")
	case t.Version < 1:
		return wrong("version")
	case !in(t.Corners.Controls, 0, 24) || !in(t.Corners.Cards, 0, 32):
		return wrong("corners")
	case !slices.Contains(buttons, t.Buttons):
		return wrong("buttons")
	case !slices.Contains(Fonts, t.Font):
		return wrong("font")
	case !in(t.Opacity, 0.5, 1):
		return wrong("opacity")
	case !allowed(l.Design, "worlds", "minimal") || !allowed(l.Tabs, "left", "top", "right") ||
		!allowed(l.Tiles, "tiny", "small", "medium", "large", "huge") || !allowed(l.Panel, "left", "right", "hidden"):
		return wrong("layout")
	}
	if b := t.Background; b != nil {
		if b.Scale == 0 {
			b.Scale = 1
		}
		if !slices.Contains(pictures, b.Picture) || b.Scale < 1 || b.Scale > 16 || !in(b.Dim, 0, 1) {
			return wrong("background")
		}
	}
	return t.readable()
}

// tidy makes a text from a stranger one line of a sensible length.
func tidy(s string, most int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsGraphic(r) { // also those that change the direction of text
			return -1
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > most {
		s = strings.TrimSpace(string(r[:most]))
	}
	return s
}

// readable makes sure that nobody is left with a launcher they cannot read, not
// even to choose another theme.
func (t *Theme) readable() error {
	c := t.Colors
	for _, p := range []struct {
		name   string
		fg, bg Color
		least  float64
	}{
		{"text, window", c.Text, c.Window, 4.5}, {"text, panel", c.Text, c.Panel, 4.5}, {"text, field", c.Text, c.Field, 4.5},
		{"text, button", c.Text, c.Button, 4.5}, {"text, dialog", c.Text, c.Dialog, 4.5}, {"text, shade", c.Text, c.Shade, 4.5},
		{"muted, window", c.Muted, c.Window, 3}, {"muted, panel", c.Muted, c.Panel, 3}, {"muted, dialog", c.Muted, c.Dialog, 3},
		{"muted, field", c.Muted, c.Field, 3}, {"onAccent, accent", c.OnAccent, c.Accent, 4.5}, {"error, dialog", c.Error, c.Dialog, 3},
	} {
		if Contrast(p.fg, p.bg) < p.least {
			return errors.New(lang.T("two colours of the theme are too much alike to read: %s", p.name))
		}
	}
	return nil
}

// Contrast is that of WCAG, from 1 for the same colour to 21.
func Contrast(a, b Color) float64 {
	light := func(c Color) float64 {
		part := func(v uint8) float64 {
			f := float64(v) / 255
			if f <= 0.04045 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		return 0.2126*part(c.R) + 0.7152*part(c.G) + 0.0722*part(c.B)
	}
	x, y := light(a), light(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// checkPicture looks at a picture before anything unpacks it.
func checkPicture(data []byte) error {
	if len(data) > maxPicture {
		return errors.New(lang.T("the picture of the theme is too large"))
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || kind == "gif" {
		return errors.New(lang.T("the picture of the theme cannot be read"))
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxSide || cfg.Height > maxSide {
		return errors.New(lang.T("the picture of the theme is too large"))
	}
	return nil
}

// Dir is the folder of all installed themes.
func Dir(d core.Dir) string { return filepath.Join(string(d), "themes") }

// Load reads an installed theme.
func Load(d core.Dir, id string) (Theme, error) {
	if !Valid(id) {
		return Theme{}, errors.New(lang.T("the theme has a wrong value for %s", "id"))
	}
	data, err := readSome(filepath.Join(Dir(d), id, file), maxText)
	if err != nil {
		return Theme{}, err
	}
	t, err := Parse(data)
	if err == nil && t.ID != id { // the folder was renamed by hand
		t.ID = id
	}
	return t, err
}

// Picture reads the background of an installed theme, checked but not unpacked.
func Picture(d core.Dir, t Theme) ([]byte, error) {
	if t.Background == nil || !Valid(t.ID) || !slices.Contains(pictures, t.Background.Picture) {
		return nil, os.ErrNotExist
	}
	data, err := readSome(filepath.Join(Dir(d), t.ID, t.Background.Picture), maxPicture)
	if err == nil {
		err = checkPicture(data)
	}
	return data, err
}

func readSome(path string, most int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return atMost(f, most)
}

func atMost(r io.Reader, most int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, most+1))
	if err == nil && int64(len(data)) > most {
		err = errors.New(lang.T("the theme is too large"))
	}
	return data, err
}

// Save writes a theme that was made here, such as from the current look.
func Save(d core.Dir, t Theme, picture []byte) (Theme, error) {
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return t, err
	}
	return install(d, append(data, '\n'), picture)
}

// List returns the installed themes by name. Those that cannot be read are left
// out, as choosing them would not work.
func List(d core.Dir) []Theme {
	folders, _ := os.ReadDir(Dir(d)) // there is none before the first theme
	var list []Theme
	for _, e := range folders {
		if t, err := Load(d, e.Name()); err == nil {
			list = append(list, t)
		}
	}
	slices.SortFunc(list, func(a, b Theme) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return list
}

// install writes a theme that was checked. The picture goes first, so that the
// theme only counts as there once it is complete.
func install(d core.Dir, data, picture []byte) (Theme, error) {
	t, err := Parse(data)
	if err != nil {
		return t, err
	}
	folder := filepath.Join(Dir(d), t.ID)
	if t.Background != nil {
		if picture == nil {
			return t, errors.New(lang.T("the picture of the theme is missing"))
		}
		if err := checkPicture(picture); err != nil {
			return t, err
		}
		if err := core.WriteFile(filepath.Join(folder, t.Background.Picture), picture); err != nil {
			return t, err
		}
	}
	return t, core.WriteFile(filepath.Join(folder, file), data)
}

// Import installs a theme from one file, which is a zip with theme.json and its
// picture, either at the top or in one folder. Anything else in it is ignored.
func Import(d core.Dir, data []byte) (Theme, error) {
	t, text, picture, err := unpack(data)
	if err != nil {
		return t, err
	}
	return install(d, text, picture)
}

// Peek reads the theme in such a file without installing it.
func Peek(data []byte) (Theme, error) {
	t, _, _, err := unpack(data)
	return t, err
}

func unpack(data []byte) (t Theme, text, picture []byte, err error) {
	if len(data) > MaxFile {
		return t, nil, nil, errors.New(lang.T("the theme is too large"))
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return t, nil, nil, errors.New(lang.T("this is not a theme for Tequila"))
	}
	// Only files with known names are read, and never written by the names here.
	read := func(name string, most int64) ([]byte, error) {
		for _, f := range z.File {
			if base := f.Name[strings.LastIndexByte(f.Name, '/')+1:]; base == name && strings.Count(f.Name, "/") <= 1 {
				r, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer r.Close()
				return atMost(r, most)
			}
		}
		return nil, os.ErrNotExist
	}
	text, err = read(file, maxText)
	if errors.Is(err, os.ErrNotExist) {
		return t, nil, nil, errors.New(lang.T("this is not a theme for Tequila"))
	}
	if err != nil {
		return t, nil, nil, err
	}
	if t, err = Parse(text); err != nil {
		return t, nil, nil, err
	}
	if t.Background != nil {
		picture, err = read(t.Background.Picture, maxPicture)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return t, nil, nil, err
		}
	}
	return t, text, picture, nil
}

// Export puts a theme into one file, to give it to others.
func Export(t Theme, picture []byte) ([]byte, error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	text, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	add := func(name string, data []byte) {
		if w, e := z.Create(name); e != nil {
			err = e
		} else if _, e := w.Write(data); e != nil {
			err = e
		}
	}
	add(file, text)
	if t.Background != nil {
		add(t.Background.Picture, picture)
	}
	if e := z.Close(); e != nil {
		err = e
	}
	return out.Bytes(), err
}

// Remove deletes a theme for good. Files that are not part of it stay, and its
// folder with them.
func Remove(d core.Dir, id string) error {
	if !Valid(id) {
		return os.ErrNotExist
	}
	folder := filepath.Join(Dir(d), id)
	err := os.Remove(filepath.Join(folder, file))
	for _, name := range pictures {
		_ = os.Remove(filepath.Join(folder, name)) // most are not there
	}
	_ = os.Remove(folder) // fails if something is left in it
	return err
}
