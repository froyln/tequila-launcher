package ui

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"slices"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/auth"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/curseforge"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// The sections of the settings page.
const (
	sectionLook = iota
	sectionThemes
	sectionPanel
	sectionInstances
	sectionDiscover
	sectionAccount
	sectionFiles
)

var sectionNames = []string{"Look", "Themes", "Side bar", "New instances", "Discover", "Account", "Files"}

// prefs is the settings page.
type prefs struct {
	section choice
	list    widget.List

	design, tabs, tiles, groups, scale, accent, shade, plain choice
	side, width, picture                                     choice
	source                                                   choice
	loader, language                                         clickable
	animate, gifs, snapshots, look, newer                    clickable
	choose, openLog, themes, auto, restart, closeIt          clickable
	parts                                                    [14]clickable
	memory                                                   stepper

	key            widget.Editor
	keySet         bool
	getKey, useKey clickable

	folder, trash, clear, share clickable
	sizes                       [3]int64 // of the cache, of the trash, and what shared mods save
	measured                    bool
}

// option is a setting with a few named values.
type option struct {
	name, detail string
	choice       *choice
	values       []string
	names        []string
	get          func() string
	set          func(string)
}

// access reads and writes a setting that is a string.
func access(v *string) (get func() string, set func(string)) {
	return func() string { return *v }, func(s string) { *v = s }
}

func (p *prefs) options(a *App) []option {
	s := &a.settings
	add := func(list []option, name, detail string, c *choice, v *string, values, names []string) []option {
		get, set := access(v)
		return append(list, option{name, detail, c, values, names, get, set})
	}
	var list []option
	sideBar := func() {
		list = add(list, lang.T("Side bar"), lang.T("Details beside the instances. When off, Play is on each instance and the rest on a right-click."), &p.side, &s.Panel,
			[]string{"hidden", "left", "right"}, []string{lang.T("Off"), lang.T("Left"), lang.T("Right")})
	}
	switch p.section.index {
	case sectionLook:
		list = add(list, lang.T("Design"), lang.T("Worlds fills the window with pictures. Minimal has small ones on a plain background."), &p.design, &s.Design,
			[]string{"minimal", "worlds"}, []string{lang.T("Minimal"), lang.T("Worlds")})
		sideBar()
		list = add(list, lang.T("Tabs"), lang.T("Where the main navigation goes."), &p.tabs, &s.Tabs,
			[]string{"left", "top", "right"}, []string{lang.T("Left"), lang.T("Top"), lang.T("Right")})
		list = add(list, lang.T("Instance size"), lang.T("Smaller ones show more at once."), &p.tiles, &s.Tiles,
			[]string{"tiny", "small", "medium", "large", "huge"}, []string{lang.T("Tiny"), lang.T("Small"), lang.T("Medium"), lang.T("Large"), lang.T("Huge")})
		list = add(list, lang.T("Groups"), lang.T("How groups of instances are laid out."), &p.groups, &s.GroupLayout,
			[]string{"beside", "below"}, []string{lang.T("Side by side"), lang.T("One below the other")})
		list = append(list, option{lang.T("Interface size"), lang.T("Text, buttons and pictures. A small window limits it."), &p.scale,
			[]string{"90", "100", "115", "130", "150"}, []string{"90%", "100%", "115%", "130%", "150%"},
			func() string { return strconv.Itoa(s.Scale) }, func(v string) { s.Scale, _ = strconv.Atoi(v) }})
		if a.look != nil {
			break // the theme chooses the colours and what lies behind
		}
		var ids, names []string
		p.accent.dots = p.accent.dots[:0]
		for _, c := range accents {
			p.accent.dots = append(p.accent.dots, c.color)
			ids, names = append(ids, c.id), append(names, lang.T(c.name))
		}
		list = add(list, lang.T("Colour"), lang.T("For buttons and whatever is selected."), &p.accent, &s.Accent, ids, names)
		ids, names = nil, nil
		p.shade.dots = p.shade.dots[:0]
		for _, c := range shades {
			p.shade.dots = append(p.shade.dots, c.color)
			ids, names = append(ids, c.id), append(names, lang.T(c.name))
		}
		list = add(list, lang.T("Background colour"), lang.T("For the window and its panels."), &p.shade, &s.Shade, ids, names)
		if a.minimal() {
			break // always plain
		}
		list = append(list, option{lang.T("Background"), lang.T("What lies behind the pages."), &p.plain,
			[]string{"false", "true"}, []string{lang.T("Blurred world"), lang.T("Plain")},
			func() string { return strconv.FormatBool(s.Plain) }, func(v string) { s.Plain = v == "true" }})
	case sectionPanel:
		sideBar()
		if s.Panel == "hidden" {
			break // the others would do nothing
		}
		list = add(list, lang.T("Width"), "", &p.width, &s.PanelWidth,
			[]string{"narrow", "medium", "wide"}, []string{lang.T("Narrow"), lang.T("Medium"), lang.T("Wide")})
		list = add(list, lang.T("Picture"), lang.T("An instance with a picture of its own always shows that one."), &p.picture, &s.PanelPicture,
			[]string{"world", "shot", "own"}, []string{lang.T("Its world"), lang.T("Last screenshot"), lang.T("My picture")})
	case sectionDiscover:
		names := make([]string, len(a.sources()))
		for i, src := range a.sources() {
			names[i] = src.Name()
		}
		list = add(list, lang.T("Open with"), lang.T("The site that Discover shows first."), &p.source, &s.Source, names, names)
	}
	return list
}

func loaderNames() []string {
	names := make([]string, len(core.Loaders))
	for i, l := range core.Loaders {
		names[i] = l.String()
	}
	return names
}

// panelParts are what can be left out of the panel: facts, then actions.
var panelParts = [14][2]string{
	{"version", "Version"}, {"memory", "Memory"}, {"mods", "Mods"}, {"worlds", "Worlds"}, {"played", "Play time"},
	{"Mods and packs", "Mods and packs"}, {"Worlds", "Worlds page"}, {"Edit", "Edit"}, {"Change group", "Change group"}, {"Open folder", "Open folder"}, {"Screenshots", "Screenshots"}, {"Duplicate", "Duplicate"}, {"Export modpack", "Export modpack"}, {"Move to trash", "Move to trash"},
}

func (p *prefs) update(gtx layout.Context, a *App) {
	for id, r := range a.player.rows {
		if r.use.Clicked(gtx) {
			a.useAccount(id)
			gtx.Execute(op.InvalidateCmd{})
		}
		if r.out.Clicked(gtx) && a.settings.HasAccount(id) {
			a.signOut(id)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	s := &a.settings
	save := false
	moved := p.section.update(gtx, len(sectionNames))
	if p.themes.Clicked(gtx) {
		p.section.index, moved = sectionThemes, true
		gtx.Execute(op.InvalidateCmd{})
	}
	if moved {
		p.list.Position = layout.Position{}
		p.measured = false
	}
	if p.section.index == sectionThemes {
		a.gallery.update(gtx, a)
	}
	for _, o := range p.options(a) {
		// Another part of the interface may have changed it.
		o.choice.index = max(slices.Index(o.values, o.get()), 0)
		if o.choice.update(gtx, len(o.values)) {
			o.set(o.values[o.choice.index])
			save = true
		}
	}
	if mb := p.memory.update(gtx, s.MemoryMB); mb != s.MemoryMB {
		s.MemoryMB, save = mb, true
	}
	for c, v := range map[*clickable]*bool{&p.openLog: &s.OpenLog, &p.closeIt: &s.CloseOnPlay, &p.animate: &s.Calm, &p.gifs: &s.Frozen, &p.snapshots: &s.Snapshots} {
		if c.Clicked(gtx) {
			*v, save = !*v, true
		}
	}
	for i := range p.parts {
		if p.parts[i].Clicked(gtx) {
			id := panelParts[i][0]
			if at := slices.Index(s.PanelHide, id); at >= 0 {
				s.PanelHide = slices.Delete(slices.Clone(s.PanelHide), at, at+1)
			} else {
				s.PanelHide = append(slices.Clone(s.PanelHide), id)
			}
			save = true
		}
	}
	if p.choose.Clicked(gtx) || p.section.index == sectionPanel && s.PanelPicture == "own" && s.Picture == "" && save {
		a.pickPicture(func(file string) {
			s.Picture, s.PanelPicture = file, "own"
			a.saveSettings()
		})
	}
	if p.updateKey(gtx, a) {
		save = true
	}
	if p.language.Clicked(gtx) {
		codes, names := []string{""}, []string{lang.T("Same as the system")}
		for _, l := range lang.Languages {
			codes, names = append(codes, l[0]), append(names, l[1])
		}
		a.pickFrom(names, slices.Index(codes, s.Language), func(i int) {
			a.settings.Language = codes[i]
			lang.Use(cmp.Or(codes[i], systemLanguage))
			a.saveSettings()
		})
	}
	if p.loader.Clicked(gtx) {
		a.pickFrom(loaderNames(), slices.Index(core.Loaders, s.Loader), func(i int) {
			a.settings.Loader = core.Loaders[i]
			a.saveSettings()
		})
	}
	if p.look.Clicked(gtx) {
		s.Quiet, save = !s.Quiet, true
		a.lookForNews()
	}
	if p.auto.Clicked(gtx) {
		s.AutoUpdate, save = !s.AutoUpdate, true
		a.lookForNews()
	}
	if p.restart.Clicked(gtx) {
		a.restart()
	}
	if p.newer.Clicked(gtx) {
		a.getNews()
	}
	if save {
		a.saveSettings()
	}
	if a.player.in.Clicked(gtx) {
		a.signIn(func() {})
	}
	if p.folder.Clicked(gtx) {
		a.open(string(a.dir))
	}
	if p.trash.Clicked(gtx) {
		a.goTo(pageTrash)
	}
	if p.share.Clicked(gtx) {
		a.shareMods()
	}
	if p.clear.Clicked(gtx) {
		a.async(func() func() {
			err := a.dir.ClearCache()
			return func() {
				p.measured = false
				if err != nil {
					a.fail(lang.T("The cache could not be cleared. %s", err.Error()))
				}
			}
		})
	}
	if p.section.index == sectionFiles && !p.measured {
		p.measured = true
		for i, size := range []func() int64{
			func() int64 { return core.Size(a.dir.Cache()) }, func() int64 { return core.Size(a.dir.Trash()) }, a.dir.Collect,
		} {
			a.async(func() func() {
				n := size()
				return func() { p.sizes[i] = n }
			})
		}
	}
}

// updateKey handles the field for the CurseForge key, which Discover shows too.
func (p *prefs) updateKey(gtx layout.Context, a *App) (save bool) {
	if !p.keySet {
		p.keySet = true
		p.key.SingleLine, p.key.Submit, p.key.Mask = true, true, '*'
		p.key.SetText(a.settings.CurseForgeKey)
	}
	use := p.useKey.Clicked(gtx)
	for {
		ev, ok := p.key.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			use = true
		}
	}
	if p.getKey.Clicked(gtx) {
		a.open("https://console.curseforge.com/")
	}
	if !use {
		return false
	}
	a.settings.CurseForgeKey = strings.TrimSpace(p.key.Text())
	a.discover.stale = true
	a.say(lang.T("CurseForge key saved."))
	return true
}

// keyField is where the user puts the CurseForge key.
func (p *prefs) keyField(gtx layout.Context, t *theme) layout.Dimensions {
	return column(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.input(gtx, &p.key, nil, lang.T("Paste your key")) }),
		gap(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = 0
			return row(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &p.useKey, gold, nil, lang.T("Save key"))
				}), gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &p.getKey, stone, nil, lang.T("Get a key"))
				}))
		}))
}

func (p *prefs) layout(gtx layout.Context, a *App) layout.Dimensions {
	p.update(gtx, a)
	t, s := a.theme, &a.settings
	var rows []layout.Widget
	var picture layout.Widget // goes before the name of the next setting
	setting := func(name, detail string, control layout.Widget) {
		face := picture
		picture = nil
		rows = append(rows, pad(11, 24, func(gtx layout.Context) layout.Dimensions {
			return beside(gtx, 220, func(gtx layout.Context) layout.Dimensions {
				head := t.strongs(text.Start, 2, 17, white, name) // a theme's font may need two lines
				if face != nil {
					words := head
					head = func(gtx layout.Context) layout.Dimensions {
						return row(gtx, layout.Rigid(face), gap(8), layout.Rigid(words))
					}
				}
				if detail == "" {
					return head(gtx)
				}
				return column(gtx,
					layout.Rigid(head), gap(2),
					layout.Rigid(t.lines(0, body, regular, mist, detail)))
			}, control)
		}))
	}
	check := func(c *clickable, on bool, name string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions { return t.checkbox(gtx, c, on, name) }
	}
	if p.section.index == sectionLook {
		setting(lang.T("Language"), lang.T("Mods and modpacks keep the texts of their authors."), width(t.fit(200), func(gtx layout.Context) layout.Dimensions {
			name := lang.T("Same as the system")
			for _, l := range lang.Languages {
				if l[0] == s.Language {
					name = l[1]
				}
			}
			return t.menuButton(gtx, &p.language, lang.T("Language"), name)
		}))
	}
	for _, o := range p.options(a) {
		setting(o.name, o.detail, func(gtx layout.Context) layout.Dimensions { return o.choice.layout(gtx, t, o.names...) })
	}
	switch p.section.index {
	case sectionThemes:
		rows = a.gallery.rows(a)
	case sectionLook:
		if a.look != nil {
			setting(lang.T("Theme: %s", a.look.Name), lang.T("It chooses the colours, the corners, the buttons and the font."), func(gtx layout.Context) layout.Dimensions {
				return t.button(gtx, &p.themes, stone, nil, lang.T("Themes"))
			})
		}
		setting(lang.T("Animations"), lang.T("Short movements when you click. They stop by themselves."), check(&p.animate, !s.Calm, lang.T("Animate")))
	case sectionPanel:
		if s.Panel == "hidden" {
			break
		}
		if s.PanelPicture == "own" {
			setting(lang.T("My picture"), lang.T("PNG, JPEG, WebP or GIF."), func(gtx layout.Context) layout.Dimensions {
				button := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &p.choose, stone, &iconPicture, lang.T("Choose"))
				})
				if s.Picture == "" {
					return row(gtx, button)
				}
				return row(gtx, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					size := image.Pt(gtx.Dp(56), gtx.Dp(42))
					defer rounded(gtx, image.Rectangle{Max: size}).Push(gtx.Ops).Pop()
					a.ownPicture(gtx, s.Picture, size)
					return layout.Dimensions{Size: size}
				}), gap(8), button)
			})
		}
		setting(lang.T("GIFs"), lang.T("They pause while another window is in front."), check(&p.gifs, !s.Frozen, lang.T("Play them")))
		rows = append(rows, pad(11, 24, func(gtx layout.Context) layout.Dimensions {
			children := []layout.FlexChild{layout.Rigid(t.strong(17, white, lang.T("What it shows"))), gap(6)}
			cols := min(max(gtx.Constraints.Max.X/gtx.Dp(180), 1), 3) // so that no name is cut
			for i := 0; i < len(panelParts); i += cols {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					var cells []layout.FlexChild
					for j := i; j < i+cols; j++ {
						cells = append(cells, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							w := gtx.Constraints.Max.X
							if j >= len(panelParts) { // the last row may be shorter
								return layout.Dimensions{Size: image.Pt(w, 0)}
							}
							gtx.Constraints.Min.X = 0
							d := t.checkbox(gtx, &p.parts[j], !slices.Contains(s.PanelHide, panelParts[j][0]), lang.T(panelParts[j][1]))
							d.Size.X = w // so that the columns line up
							return d
						}))
					}
					return row(gtx, cells...)
				}))
			}
			return column(gtx, children...)
		}))
	case sectionInstances:
		setting(lang.T("Mod loader"), lang.T("Chosen beforehand when you make an instance."), width(t.fit(200), func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return t.menuButton(gtx, &p.loader, lang.T("Mod loader"), core.Loaders[max(slices.Index(core.Loaders, s.Loader), 0)].String())
		}))
		setting(memoryTitle(s.MemoryMB), lang.T("Instances you already have keep their own amount."), func(gtx layout.Context) layout.Dimensions {
			return p.memory.layout(gtx, t, s.MemoryMB)
		})
		setting(lang.T("Snapshots"), lang.T("Test versions of Minecraft. They can damage worlds, so keep backups."), check(&p.snapshots, s.Snapshots, lang.T("Show snapshots")))
	case sectionDiscover:
		detail := lang.T("CurseForge only answers programs with a key. Yours is free, and it stays on this computer.")
		if curseforge.BuildKey != "" {
			detail = lang.T("Tequila has a key for CurseForge. One of your own is optional, and it stays on this computer.")
		}
		setting(lang.T("CurseForge key"), detail,
			width(300, func(gtx layout.Context) layout.Dimensions { return p.keyField(gtx, t) }))
	case sectionAccount:
		if a.player.rows == nil {
			a.player.rows = map[string]*accountRow{}
		}
		for _, who := range s.Accounts {
			r := a.player.rows[who.ID]
			if r == nil {
				r = new(accountRow)
				a.player.rows[who.ID] = r
			}
			active := who.ID == s.AccountID
			detail := lang.T("Signed in with Microsoft.")
			if active {
				detail = lang.T("Active. Signed in with Microsoft, and the secret for it lies in your system's keychain.")
			}
			picture = a.head(who.ID, who.Name, 20, mist)
			setting(who.Name, detail, func(gtx layout.Context) layout.Dimensions {
				out := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &r.out, stone, nil, lang.T("Sign out"))
				})
				if active {
					return row(gtx, out)
				}
				return row(gtx, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.button(gtx, &r.use, stone, nil, lang.T("Use"))
				}), gap(8), out)
			})
		}
		add := func(text string, face color.NRGBA) layout.Widget {
			return func(gtx layout.Context) layout.Dimensions {
				return t.button(gtx, &a.player.in, face, &iconPlayer, text)
			}
		}
		switch {
		case auth.ClientID == "" && len(s.Accounts) > 0:
		case auth.ClientID == "":
			setting(lang.T("Not signed in"), lang.T("Signing in is not possible yet: Mojang has to approve Tequila first. Until then Minecraft cannot be started."),
				func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} })
		case len(s.Accounts) > 0:
			setting(lang.T("Another account"), "", add(lang.T("Add account"), stone))
		default:
			setting(lang.T("Not signed in"), lang.T("Minecraft needs the Microsoft account that owns it. Your password stays between you and Microsoft."), add(lang.T("Sign in"), gold))
		}
	case sectionFiles:
		switch v := a.news.release.Version; {
		case a.news.ready != "":
			setting(lang.T("Tequila %s is ready", a.news.ready), lang.T("It is used the next time you open Tequila."), func(gtx layout.Context) layout.Dimensions {
				return t.button(gtx, &p.restart, gold, nil, lang.T("Restart now"))
			})
		case v != "" && a.canUpdate():
			setting(lang.T("Tequila %s is out", v), lang.T("Tequila closes and opens again as the new version. Your instances stay as they are."), func(gtx layout.Context) layout.Dimensions {
				if j := a.jobs[updateKey]; j != nil {
					verb := lang.T("Cancel")
					if j.silent {
						verb = lang.T("Updating")
					}
					text, _ := a.progress(gtx, updateKey, verb)
					return t.button(gtx, &p.newer, stone, nil, text)
				}
				return t.button(gtx, &p.newer, gold, nil, lang.T("Update"))
			})
		case v != "":
			setting(lang.T("Tequila %s is out", v), lang.T("Close Tequila before you install it. Your instances stay as they are."), func(gtx layout.Context) layout.Dimensions {
				return t.button(gtx, &p.newer, gold, nil, lang.T("Open page"))
			})
		}
		setting(lang.T("Tequila %s", web.Version), lang.T("When it starts, it can ask GitHub whether there is a newer version."), check(&p.look, !s.Quiet, lang.T("Look for new versions")))
		if a.news.possible && !s.Quiet {
			setting(lang.T("Automatic updates"), lang.T("New versions are installed while you use Tequila. They are there the next time you open it."), check(&p.auto, s.AutoUpdate, lang.T("Update by itself")))
		}
		setting(lang.T("Log"), lang.T("What the game writes while it runs."), check(&p.openLog, s.OpenLog, lang.T("Open when a game starts")))
		setting(lang.T("While you play"), lang.T("Your play time still counts, but Tequila has to be open to tell you why a game crashed."), check(&p.closeIt, s.CloseOnPlay, lang.T("Close Tequila when a game starts")))
		setting(lang.T("Data folder"), string(a.dir), func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &p.folder, stone, &iconFolder, lang.T("Open folder"))
		})
		setting(lang.T("Cache"), lang.T("%s. Pictures and lists that are made or downloaded again when needed.", megabytes(p.sizes[0])), func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &p.clear, stone, nil, lang.T("Clear"))
		})
		shared := lang.T("New downloads are shared by themselves. This looks for the same files in instances that you already have.")
		if p.sizes[2] > 0 {
			shared = lang.T("Saves %s, as instances with the same mods have one copy together. %s", gigabytes(p.sizes[2]), shared)
		}
		setting(lang.T("Shared mods"), shared, func(gtx layout.Context) layout.Dimensions {
			if text, busy := a.progress(gtx, shareKey, lang.T("Stop")); busy {
				return t.button(gtx, &p.share, stone, &iconClose, text)
			}
			return t.button(gtx, &p.share, stone, nil, lang.T("Share now"))
		})
		setting(lang.T("Trash"), lang.T("%s. What you removed can be put back or deleted for good.", megabytes(p.sizes[1])), func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &p.trash, stone, &iconTrash, lang.T("Open trash"))
		})
	}
	size := gtx.Constraints.Max
	gtx.Constraints.Min = image.Point{}
	options := func(gtx layout.Context) layout.Dimensions {
		return panel(gtx, func(gtx layout.Context) layout.Dimensions {
			return t.list(gtx, &p.list, len(rows), func(gtx layout.Context, i int) layout.Dimensions { return rows[i](gtx) })
		})
	}
	layout.Inset{Top: 14, Left: 24, Right: 24, Bottom: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if a.wide {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(width(170, func(gtx layout.Context) layout.Dimensions {
					return p.section.column(gtx, t, lang.All(sectionNames...)...)
				})),
				gap(24),
				layout.Rigid(width(900, options)))
		}
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return p.section.layout(gtx, t, lang.All(sectionNames...)...)
			}),
			gap(14),
			layout.Rigid(width(860, options)))
	})
	return layout.Dimensions{Size: size}
}

// gigabytes is for what may be large.
func gigabytes(n int64) string {
	if n < 1e9 {
		return megabytes(n)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

func megabytes(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/1e6) }
