package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/x/explorer"

	"github.com/froyln/tequila-launcher/internal/mojang"
	"github.com/froyln/tequila-launcher/internal/skin"
)

// skins is the page with the user's skins. The selected one stands in the
// panel and can be turned with the mouse.
type skins struct {
	items    []*skinItem
	loaded   bool
	selected string // file name
	list     widget.List

	add, first clickable
	player     widget.Editor
	get        clickable
	busy       bool

	model   *skin.Skin
	modelOf string // file name the model was read from
	err     error
	yaw     float32 // degrees
	turned  glide
	drag    struct{ _ byte } // event tag
	dragAt  float32
	held    bool
	drawn   pose
	img     paint.ImageOp

	use, folder, trash, swap clickable
}

type skinItem struct {
	file  string
	click clickable
}

// pose is everything the picture of the player depends on.
type pose struct {
	model  *skin.Skin
	yaw    float32
	size   image.Point
	smooth bool
}

// skinName turns a file name into something to read.
func skinName(file string) string {
	return strings.ReplaceAll(strings.TrimSuffix(file, filepath.Ext(file)), "-", " ")
}

func (s *skins) reload(a *App) {
	a.async(func() func() {
		files, err := a.dir.ListSkins()
		return func() {
			if err != nil {
				a.fail("Your skins could not be listed. " + err.Error())
				return
			}
			items := make([]*skinItem, len(files))
			for i, f := range files {
				items[i] = &skinItem{file: f}
				if j := slices.IndexFunc(s.items, func(it *skinItem) bool { return it.file == f }); j >= 0 {
					items[i] = s.items[j]
				}
			}
			s.items = items
			if !s.loaded && slices.Contains(files, a.settings.Skin) {
				s.choose(a, a.settings.Skin)
			}
			if !slices.Contains(files, s.selected) {
				s.selected = ""
			}
			s.loaded = true
		}
	})
}

func readSkin(path string) (*skin.Skin, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return skin.Decode(data)
}

// choose selects a skin and gives it a twirl.
func (s *skins) choose(a *App, file string) {
	s.selected, s.yaw = file, 25
	s.turned.from(-150)
	if s.modelOf == file {
		return
	}
	a.async(func() func() {
		m, err := readSkin(filepath.Join(a.dir.Skins(), file))
		return func() {
			if s.selected == file {
				s.model, s.modelOf, s.err = m, file, err
			}
		}
	})
}

// save checks a skin and adds it to the user's own.
func (s *skins) save(a *App, name string, load func() ([]byte, error)) {
	s.busy = true
	a.async(func() func() {
		data, err := load()
		if err == nil {
			_, err = skin.Decode(data)
		}
		file := ""
		if err == nil {
			file, err = a.dir.AddSkin(name, data)
		}
		return func() {
			s.busy = false
			if errors.Is(err, explorer.ErrUserDecline) {
				return
			}
			if err != nil {
				a.fail("The skin was not added: " + err.Error() + ".")
				return
			}
			s.player.SetText("")
			s.choose(a, file)
			s.reload(a)
		}
	})
}

func (s *skins) pickFile(a *App) {
	if a.pick == nil {
		return
	}
	s.save(a, "skin", func() ([]byte, error) {
		f, err := a.pick()
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, 1<<20)) // a skin is a few kilobytes
	})
}

func (s *skins) update(gtx layout.Context, a *App) {
	if (s.add.Clicked(gtx) || s.first.Clicked(gtx)) && !s.busy {
		s.pickFile(a)
	}
	s.player.SingleLine, s.player.Submit, s.player.MaxLen = true, true, 16
	fetch := s.get.Clicked(gtx)
	for {
		ev, ok := s.player.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			fetch = true
		}
	}
	if name := strings.TrimSpace(s.player.Text()); fetch && name != "" && !s.busy {
		s.save(a, name, func() ([]byte, error) { return mojang.FetchSkin(context.Background(), name) })
	}
	for _, it := range s.items {
		if it.click.Clicked(gtx) {
			s.choose(a, it.file)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	if s.selected == "" {
		return
	}
	if s.use.Clicked(gtx) {
		a.settings.Skin = s.selected
		a.saveSettings()
	}
	if s.folder.Clicked(gtx) {
		a.open(a.dir.Skins())
	}
	if s.swap.Clicked(gtx) {
		a.swapPanel()
	}
	if s.trash.Clicked(gtx) {
		file := s.selected
		a.ask("Move "+skinName(file)+" to the trash?", "You can still get it back from the trash folder in the launcher's data folder.",
			"Keep it", "Move to trash", func() {
				if err := a.dir.TrashFile(filepath.Join(a.dir.Skins(), file)); err != nil {
					a.fail("Could not move the skin to the trash. " + err.Error())
					return
				}
				if a.settings.Skin == file {
					a.settings.Skin = ""
					a.saveSettings()
				}
				s.reload(a)
			})
	}
}

func (s *skins) layout(gtx layout.Context, a *App) layout.Dimensions {
	s.update(gtx, a)
	t, size := a.theme, gtx.Constraints.Max
	return layout.Inset{Top: 12, Left: 24, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				ready := gtx
				if s.busy {
					ready = gtx.Disabled()
				}
				return row(gtx,
					layout.Rigid(func(layout.Context) layout.Dimensions {
						return t.button(shrinkTo(ready), &s.add, gold, &iconPlus, "Add a skin")
					}),
					gap(12),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return t.input(gtx, &s.player, &iconPlayer, "Or type a player name to copy theirs")
					}),
					gap(8),
					layout.Rigid(func(layout.Context) layout.Dimensions { return t.button(shrinkTo(ready), &s.get, stone, nil, "Copy") }),
					gap(12))
			}),
			gap(16),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if !s.loaded {
					return layout.Dimensions{Size: size}
				}
				if len(s.items) == 0 {
					return t.message(gtx, "No skins yet", "Add a skin file from your computer, or type the name of a player above.", func(gtx layout.Context) layout.Dimensions {
						return t.button(gtx, &s.first, gold, &iconPlus, "Choose a file")
					})
				}
				return t.grid(gtx, &s.list, len(s.items), 132, func(gtx layout.Context, i int) layout.Dimensions { return s.tile(gtx, a, s.items[i]) })
			}))
	})
}

// shrinkTo lets a widget be smaller than the space it is given.
func shrinkTo(gtx layout.Context) layout.Context {
	gtx.Constraints.Min = image.Point{}
	return gtx
}

func (s *skins) tile(gtx layout.Context, a *App, it *skinItem) layout.Dimensions {
	t := a.theme
	chosen := it.file == s.selected
	return it.click.layout(gtx, skinName(it.file), func(gtx layout.Context) layout.Dimensions {
		semantic.SelectedOp(chosen).Add(gtx.Ops)
		w := gtx.Constraints.Max.X
		size := image.Pt(w, w*3/2)
		box := image.Rect(0, 0, w, size.Y+gtx.Dp(50))
		face, edge, thick := obsidian, hollow, gtx.Dp(px)
		if it.click.Hovered() {
			face, edge = pebble, stone
		}
		if chosen {
			face, edge, thick = pebble, gold, 2*thick
		}
		fill(gtx, face, box)
		p := a.local.get("skin "+it.file, func() (image.Image, error) {
			m, err := readSkin(filepath.Join(a.dir.Skins(), it.file))
			if err != nil {
				return nil, err
			}
			return m.Render(25*math.Pi/180, 200, 300, true), nil
		})
		if p != nil {
			cover(gtx, p.img, size)
		}
		off := op.Offset(image.Pt(gtx.Dp(9), size.Y)).Push(gtx.Ops)
		gtx.Constraints = layout.Constraints{Max: image.Pt(w-gtx.Dp(18), gtx.Dp(50))}
		note := t.text(small, regular, mist, "")
		if it.file == a.settings.Skin {
			note = t.text(small, medium, gold, "In use")
		}
		column(gtx, layout.Rigid(t.pixel(label, white, skinName(it.file))), layout.Rigid(note))
		off.Pop()
		frame(gtx, edge, box, thick)
		return layout.Dimensions{Size: box.Max}
	})
}

// layoutPanel draws the player, over the world the backdrop has put there.
func (s *skins) layoutPanel(gtx layout.Context, a *App) layout.Dimensions {
	t, size := a.theme, gtx.Constraints.Max
	if s.selected == "" {
		return layout.Dimensions{Size: size}
	}
	below := gtx.Dp(236)
	s.player3D(gtx, image.Pt(size.X, size.Y-below))
	a.swapButton(gtx, &s.swap)
	layout.S.Layout(gtx, pad(20, 24, func(gtx layout.Context) layout.Dimensions {
		arms, using := "Classic arms", s.selected == a.settings.Skin
		if s.model != nil && s.model.Slim {
			arms = "Slim arms"
		}
		note := "The game will show it once you can sign in here."
		if s.err != nil {
			arms, note = "Not a usable skin", s.err.Error()
		}
		return column(gtx,
			layout.Rigid(t.pixel(38, white, skinName(s.selected))),
			layout.Rigid(t.lit(16, white, arms)),
			gap(12),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				name := "Use this skin"
				if using {
					name = "In use"
				}
				if using || s.err != nil {
					gtx = gtx.Disabled()
				}
				return t.button(gtx, &s.use, gold, nil, name)
			}),
			gap(8),
			layout.Rigid(t.lines(2, small, medium, mist, note)),
			gap(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.actionRow(gtx, &s.folder, action{name: "Open folder", icon: &iconFolder}, alpha(obsidian, 0xd8))
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.actionRow(gtx, &s.trash, action{name: "Move to trash", icon: &iconTrash}, alpha(obsidian, 0xd8))
			}))
	}))
	return layout.Dimensions{Size: size}
}

// player3D draws the player and lets the mouse turn them. The picture is only
// painted again when something about it changes.
func (s *skins) player3D(gtx layout.Context, size image.Point) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &s.drag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Drag:
			s.yaw += (e.Position.X - s.dragAt) * 0.7 / gtx.Metric.PxPerDp
			s.turned.from(s.yaw)
			s.dragAt = e.Position.X
		default:
			s.held, s.dragAt = e.Kind == pointer.Press, e.Position.X
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &s.drag)
	pointer.CursorGrab.Add(gtx.Ops)
	if s.model == nil || size.X < 1 || size.Y < 1 {
		return
	}
	yaw := s.turned.to(gtx, s.yaw, 7)
	// Beyond this height more pixels are not worth the time.
	h := min(size.Y, 560)
	want := pose{s.model, yaw, image.Pt(size.X*h/size.Y, h), !s.held && yaw == s.yaw}
	if want != s.drawn {
		s.drawn = want
		s.img = paint.NewImageOp(s.model.Render(float64(yaw)*math.Pi/180, want.size.X, want.size.Y, want.smooth))
	}
	coverAt(gtx, s.img, size, 0.5, 1, f32.Point{})
	semantic.LabelOp(fmt.Sprintf("%s, drag to turn", skinName(s.selected))).Add(gtx.Ops)
}
