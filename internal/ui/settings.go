package ui

import (
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/auth"
	"github.com/froyln/tequila-launcher/internal/core"
)

// The sections of the settings page.
const (
	sectionLook = iota
	sectionPanel
	sectionInstances
	sectionDiscover
	sectionAccount
	sectionFiles
)

var sectionNames = []string{"Look", "Side bar", "New instances", "Discover", "Account", "Files"}

// prefs is the settings page.
type prefs struct {
	section choice
	list    widget.List

	design, tabs, tiles, scale, accent, plain choice
	side, width, picture                      choice
	source                                    choice
	loader                                    clickable
	animate, gifs, snapshots                  clickable
	choose                                    clickable
	parts                                     [13]clickable
	memory                                    stepper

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
		list = add(list, "Side bar", "Details beside the instances. When off, Play is on each instance and the rest on a right-click.", &p.side, &s.Panel,
			[]string{"hidden", "left", "right"}, []string{"Off", "Left", "Right"})
	}
	switch p.section.index {
	case sectionLook:
		list = add(list, "Design", "Worlds fills the window with pictures. Minimal has small ones on a plain background.", &p.design, &s.Design,
			[]string{"worlds", "minimal"}, []string{"Worlds", "Minimal"})
		sideBar()
		list = add(list, "Tabs", "Where the main navigation goes.", &p.tabs, &s.Tabs,
			[]string{"left", "top", "right"}, []string{"Left", "Top", "Right"})
		list = add(list, "Instance size", "Smaller ones show more at once.", &p.tiles, &s.Tiles,
			[]string{"tiny", "small", "medium", "large", "huge"}, []string{"Tiny", "Small", "Medium", "Large", "Huge"})
		list = append(list, option{"Interface size", "Text, buttons and pictures. A small window limits it.", &p.scale,
			[]string{"90", "100", "115", "130", "150"}, []string{"90%", "100%", "115%", "130%", "150%"},
			func() string { return strconv.Itoa(s.Scale) }, func(v string) { s.Scale, _ = strconv.Atoi(v) }})
		var ids, names []string
		p.accent.dots = p.accent.dots[:0]
		for _, c := range accents {
			p.accent.dots = append(p.accent.dots, c.color)
			ids, names = append(ids, c.id), append(names, c.name)
		}
		list = add(list, "Colour", "For buttons and whatever is selected.", &p.accent, &s.Accent, ids, names)
		if a.minimal() {
			break // always plain
		}
		list = append(list, option{"Background", "What lies behind the pages.", &p.plain,
			[]string{"false", "true"}, []string{"Blurred world", "Plain"},
			func() string { return strconv.FormatBool(s.Plain) }, func(v string) { s.Plain = v == "true" }})
	case sectionPanel:
		sideBar()
		if s.Panel == "hidden" {
			break // the others would do nothing
		}
		list = add(list, "Width", "", &p.width, &s.PanelWidth,
			[]string{"narrow", "medium", "wide"}, []string{"Narrow", "Medium", "Wide"})
		list = add(list, "Picture", "An instance with a picture of its own always shows that one.", &p.picture, &s.PanelPicture,
			[]string{"world", "shot", "own"}, []string{"Its world", "Last screenshot", "My picture"})
	case sectionDiscover:
		names := make([]string, len(a.sources()))
		for i, src := range a.sources() {
			names[i] = src.Name()
		}
		list = add(list, "Open with", "The site that Discover shows first.", &p.source, &s.Source, names, names)
	}
	return list
}

func loaderIDs() []string {
	ids := make([]string, len(core.Loaders))
	for i, l := range core.Loaders {
		ids[i] = string(l)
	}
	return ids
}

func loaderNames() []string {
	names := make([]string, len(core.Loaders))
	for i, l := range core.Loaders {
		names[i] = l.String()
	}
	return names
}

// panelParts are what can be left out of the panel: facts, then actions.
var panelParts = [13][2]string{
	{"version", "Version"}, {"memory", "Memory"}, {"mods", "Mods"}, {"worlds", "Worlds"}, {"played", "Play time"},
	{"Mods and packs", "Mods and packs"}, {"Worlds", "Worlds page"}, {"Edit", "Edit"}, {"Open folder", "Open folder"}, {"Screenshots", "Screenshots"}, {"Duplicate", "Duplicate"}, {"Export modpack", "Export modpack"}, {"Move to trash", "Move to trash"},
}

func (p *prefs) update(gtx layout.Context, a *App) {
	s := &a.settings
	save := false
	if p.section.update(gtx, len(sectionNames)) {
		p.list.Position = layout.Position{}
		p.measured = false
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
	for c, v := range map[*clickable]*bool{&p.animate: &s.Calm, &p.gifs: &s.Frozen, &p.snapshots: &s.Snapshots} {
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
	if p.loader.Clicked(gtx) {
		a.pickFrom(loaderNames(), slices.Index(core.Loaders, s.Loader), func(i int) {
			a.settings.Loader = core.Loaders[i]
			a.saveSettings()
		})
	}
	if save {
		a.saveSettings()
	}
	if a.player.in.Clicked(gtx) {
		a.signIn(func() {})
	}
	if a.player.out.Clicked(gtx) {
		a.signOut()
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
					a.fail("The cache could not be cleared. " + err.Error())
				}
			}
		})
	}
	if p.section.index == sectionFiles && !p.measured {
		p.measured = true
		a.async(func() func() {
			sizes := [3]int64{core.Size(a.dir.Cache()), core.Size(a.dir.Trash()), a.dir.Collect()}
			return func() { p.sizes = sizes }
		})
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
	a.say("CurseForge key saved.")
	return true
}

// keyField is where the user puts the CurseForge key.
func (p *prefs) keyField(gtx layout.Context, t *theme) layout.Dimensions {
	return column(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.input(gtx, &p.key, nil, "Paste your key") }),
		gap(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = 0
			return row(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, &p.useKey, gold, nil, "Save key") }), gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return t.button(gtx, &p.getKey, stone, nil, "Get a key") }))
		}))
}

func (p *prefs) layout(gtx layout.Context, a *App) layout.Dimensions {
	p.update(gtx, a)
	t, s := a.theme, &a.settings
	var rows []layout.Widget
	setting := func(name, detail string, control layout.Widget) {
		rows = append(rows, pad(11, 24, func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if detail == "" {
						return t.strong(17, white, name)(gtx)
					}
					return column(gtx,
						layout.Rigid(t.strong(17, white, name)), gap(2),
						layout.Rigid(t.lines(0, body, regular, mist, detail)))
				}),
				gap(24), layout.Rigid(control))
		}))
	}
	check := func(c *clickable, on bool, name string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions { return t.checkbox(gtx, c, on, name) }
	}
	for _, o := range p.options(a) {
		setting(o.name, o.detail, func(gtx layout.Context) layout.Dimensions { return o.choice.layout(gtx, t, o.names...) })
	}
	switch p.section.index {
	case sectionLook:
		setting("Animations", "Short movements when you click. They stop by themselves.", check(&p.animate, !s.Calm, "Animate"))
	case sectionPanel:
		if s.Panel == "hidden" {
			break
		}
		if s.PanelPicture == "own" {
			setting("My picture", "PNG, JPEG, WebP or GIF.", func(gtx layout.Context) layout.Dimensions {
				return t.button(gtx, &p.choose, stone, &iconPicture, "Choose")
			})
		}
		setting("GIFs", "They pause while another window is in front.", check(&p.gifs, !s.Frozen, "Play"))
		rows = append(rows, pad(11, 24, func(gtx layout.Context) layout.Dimensions {
			children := []layout.FlexChild{layout.Rigid(t.strong(17, white, "What it shows")), gap(6)}
			const cols = 3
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
							d := t.checkbox(gtx, &p.parts[j], !slices.Contains(s.PanelHide, panelParts[j][0]), panelParts[j][1])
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
		setting("Mod loader", "Chosen beforehand when you make an instance.", width(200, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return t.menuButton(gtx, &p.loader, "Mod loader", core.Loaders[max(slices.Index(core.Loaders, s.Loader), 0)].String())
		}))
		setting(memoryTitle(s.MemoryMB), "Instances you already have keep their own amount.", func(gtx layout.Context) layout.Dimensions {
			return p.memory.layout(gtx, t, s.MemoryMB)
		})
		setting("Snapshots", "Test versions of Minecraft. They can damage worlds, so keep backups.", check(&p.snapshots, s.Snapshots, "Show snapshots"))
	case sectionDiscover:
		setting("CurseForge key", "CurseForge only answers programs with a key. Yours is free, and it stays on this computer.",
			width(300, func(gtx layout.Context) layout.Dimensions { return p.keyField(gtx, t) }))
	case sectionAccount:
		switch {
		case s.AccountID != "":
			setting(s.Account, "Signed in with Microsoft. The secret for it lies in your system's keychain.", func(gtx layout.Context) layout.Dimensions {
				return t.button(gtx, &a.player.out, stone, nil, "Sign out")
			})
		case auth.ClientID == "":
			setting("Not signed in", "Signing in is not possible yet: Mojang has to approve Tequila first. Until then Minecraft cannot be started.",
				func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} })
		default:
			setting("Not signed in", "Minecraft needs the Microsoft account that owns it. Your password stays between you and Microsoft.", func(gtx layout.Context) layout.Dimensions {
				return t.button(gtx, &a.player.in, gold, &iconPlayer, "Sign in")
			})
		}
	case sectionFiles:
		setting("Data folder", string(a.dir), func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &p.folder, stone, &iconFolder, "Open folder")
		})
		setting("Cache", megabytes(p.sizes[0])+". Pictures and lists that are made or downloaded again when needed.", func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &p.clear, stone, nil, "Clear")
		})
		shared := "New downloads are shared by themselves. This looks for the same files in instances that you already have."
		if p.sizes[2] > 0 {
			shared = "Saves " + gigabytes(p.sizes[2]) + ", as instances with the same mods have one copy together. " + shared
		}
		setting("Shared mods", shared, func(gtx layout.Context) layout.Dimensions {
			if text, busy := a.progress(gtx, shareKey, "Stop"); busy {
				return t.button(gtx, &p.share, stone, &iconClose, text)
			}
			return t.button(gtx, &p.share, stone, nil, "Share now")
		})
		setting("Trash", megabytes(p.sizes[1])+". What you removed can be put back or deleted for good.", func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &p.trash, stone, &iconTrash, "Open trash")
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
				layout.Rigid(width(170, func(gtx layout.Context) layout.Dimensions { return p.section.column(gtx, t, sectionNames...) })),
				gap(24),
				layout.Rigid(width(900, options)))
		}
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return p.section.layout(gtx, t, sectionNames...) }),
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
