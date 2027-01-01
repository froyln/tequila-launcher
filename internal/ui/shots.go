package ui

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// shots is the page with the screenshots of every instance.
type shots struct {
	items  []*shotItem // grouped by instance, the one played last first
	loaded bool
	turn   int // of the last reload
	search widget.Editor
	list   widget.List
	shown  []*shotItem // those matching the search, in the chosen order
	sortBy clickable

	open                            string // path of the one filling the window
	prev, next, file, folder, trash clickable
	done                            clickable
}

type shotItem struct {
	core.Shot
	name  string // of the instance
	click clickable
}

func (s *shots) reload(a *App) {
	last := a.turn(&s.turn)
	a.async(func() func() {
		list, _ := a.dir.ListInstances() // the library reports damaged ones
		var groups [][]*shotItem
		for _, in := range list {
			var g []*shotItem
			for _, sh := range a.dir.Shots(in.ID) {
				g = append(g, &shotItem{Shot: sh, name: in.Name})
			}
			if len(g) > 0 {
				groups = append(groups, g)
			}
		}
		slices.SortStableFunc(groups, func(x, y []*shotItem) int { return y[0].Taken.Compare(x[0].Taken) })
		items := slices.Concat(groups...)
		return func() {
			if !last() {
				return
			}
			old := map[string]*shotItem{}
			for _, it := range s.items {
				old[it.Path] = it
			}
			for i, it := range items {
				if o := old[it.Path]; o != nil {
					o.Shot, o.name = it.Shot, it.name
					items[i] = o
				}
			}
			s.items, s.loaded = items, true
		}
	})
}

var (
	shotOrders     = []string{"instance", "new", "old"}
	shotOrderNames = []string{"Instance", "Newest", "Oldest"}
)

// match collects the screenshots of instances matching the search.
func (s *shots) match(a *App) {
	text := strings.ToLower(strings.TrimSpace(s.search.Text()))
	s.shown = s.shown[:0]
	for _, it := range s.items {
		if strings.Contains(strings.ToLower(it.name), text) {
			s.shown = append(s.shown, it)
		}
	}
	switch a.settings.ShotSort {
	case "new":
		slices.SortStableFunc(s.shown, func(x, y *shotItem) int { return y.Taken.Compare(x.Taken) })
	case "old":
		slices.SortStableFunc(s.shown, func(x, y *shotItem) int { return x.Taken.Compare(y.Taken) })
	}
}

// loadShot reads a screenshot and makes it smaller.
func loadShot(path string, size image.Point, crop bool) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 {
		return nil, errors.New(lang.T("the screenshot has an unreasonable size"))
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	return shrink(img, size, crop), nil
}

func (a *App) shot(path string, side int) *picture {
	return a.local.get(shotName(path, side), side > tileSide, func() (image.Image, error) {
		load := func() (image.Image, error) {
			return loadShot(path, image.Pt(side, side*9/16), side == tileSide)
		}
		if side != tileSide {
			return load()
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		// ponytail: small pictures of deleted screenshots stay until the cache is
		// cleared. Remove the oldest ones if that ever takes much space.
		sum := sha1.Sum(fmt.Append(nil, path, info.Size(), info.ModTime().UnixNano()))
		return kept(filepath.Join(a.dir.Cache(), "shots", hex.EncodeToString(sum[:])+".jpg"), load)
	})
}

func shotName(path string, side int) string { return fmt.Sprint("shot ", side, " ", path) }

func (s *shots) layout(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	s.search.SingleLine = true
	if changed(gtx, &s.search) {
		s.list.Position = layout.Position{}
	}
	order := max(slices.Index(shotOrders, a.settings.ShotSort), 0)
	if s.sortBy.Clicked(gtx) {
		a.pickFrom(lang.All(shotOrderNames...), order, func(i int) {
			a.settings.ShotSort = shotOrders[i]
			a.saveSettings()
			s.list.Position = layout.Position{}
		})
	}
	s.match(a)
	for _, it := range s.shown {
		if it.click.Clicked(gtx) {
			s.open = it.Path
			a.enter.from(18)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	return layout.Inset{Top: 12, Left: 24, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(s.items) == 0 {
					return layout.Dimensions{} // nothing to search
				}
				return layout.Inset{Bottom: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return row(gtx, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return t.input(gtx, &s.search, &iconSearch, lang.T("Search by instance"))
					}), gap(8), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.menuButton(gtx, &s.sortBy, lang.T("Sort"), lang.T(shotOrderNames[order]))
					}), gap(12))
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				switch {
				case !s.loaded:
					return layout.Dimensions{Size: gtx.Constraints.Max}
				case len(s.items) == 0:
					return t.message(gtx, lang.T("No screenshots yet"), lang.T("Press F2 in the game to take one. Those of all your instances show up here."), nil)
				case len(s.shown) == 0:
					return t.message(gtx, lang.T("No screenshots found"), lang.T("No instance with that name has any."), nil)
				}
				return s.grid(gtx, a)
			}))
	})
}

// grid shows the screenshots below headings, which are instances or months.
// Small groups stand side by side, as on the page with the instances.
func (s *shots) grid(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	space := gtx.Dp(12)
	cols := max(gtx.Constraints.Max.X/(gtx.Dp(200)+space), 1)
	w := gtx.Constraints.Max.X/cols - space
	grouped := !slices.Contains(shotOrders[1:], a.settings.ShotSort)
	together := func(x, y *shotItem) bool {
		if grouped {
			return x.Instance == y.Instance
		}
		return x.Taken.Year() == y.Taken.Year() && x.Taken.Month() == y.Taken.Month()
	}
	type part struct {
		at    int // the column it starts in
		name  string
		items []*shotItem
		count int
	}
	var lines [][]part // a part without a name goes on from the line above
	used := cols
	for rest := s.shown; len(rest) > 0; {
		n := slices.IndexFunc(rest, func(it *shotItem) bool { return !together(it, rest[0]) })
		if n < 0 {
			n = len(rest)
		}
		p := part{name: rest[0].name, count: n}
		if !grouped {
			p.name = lang.Date(rest[0].Taken, "January 2006")
		}
		if used+n <= cols {
			p.at, p.items = used, rest[:n]
			lines[len(lines)-1] = append(lines[len(lines)-1], p)
			used += n
		} else {
			for some := range slices.Chunk(rest[:n], cols) {
				p.items = some
				lines = append(lines, []part{p})
				p.name = ""
			}
			if used = n; n > cols {
				used = cols
			}
		}
		rest = rest[n:]
	}
	return t.list(gtx, &s.list, len(lines), func(gtx layout.Context, i int) layout.Dimensions {
		size := image.Pt(gtx.Constraints.Max.X, 0)
		for _, p := range lines[i] {
			top := 0
			if p.name != "" {
				gtx := gtx
				gtx.Constraints = layout.Constraints{Max: image.Pt(len(p.items)*(w+space)-space, gtx.Constraints.Max.Y)}
				off := op.Offset(image.Pt(p.at*(w+space), 0)).Push(gtx.Ops)
				top = pad(6, 0, func(gtx layout.Context) layout.Dimensions {
					return row(gtx, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = 0
						return row(gtx, layout.Rigid(t.strong(17, mist, p.name)), gap(10), layout.Rigid(t.text(small, medium, mist, strconv.Itoa(p.count))))
					}))
				})(gtx).Size.Y
				off.Pop()
			}
			for j, it := range p.items {
				off := op.Offset(image.Pt((p.at+j)*(w+space), top)).Push(gtx.Ops)
				d := s.tile(gtx, a, it, image.Pt(w, w*9/16), !grouped)
				size.Y = max(size.Y, top+d.Size.Y+gtx.Dp(12))
				off.Pop()
			}
		}
		return layout.Dimensions{Size: size}
	})
}

func (it *shotItem) taken() string { return lang.Date(it.Taken, "2 Jan 2006, 15:04") }

func (s *shots) tile(gtx layout.Context, a *App, it *shotItem, size image.Point, named bool) layout.Dimensions {
	t := a.theme
	return it.click.layout(gtx, lang.T("Screenshot from %s", it.taken()), func(gtx layout.Context) layout.Dimensions {
		box := image.Rectangle{Max: size}
		area := rounded(gtx, box).Push(gtx.Ops)
		fill(gtx, obsidian, box)
		if p := a.shot(it.Path, tileSide); p != nil {
			cover(gtx, p.img, size)
		}
		if it.click.Hovered() {
			fill(gtx, alpha(white, 0x18), box)
		}
		area.Pop()
		defer op.Offset(image.Pt(gtx.Dp(2), size.Y+gtx.Dp(6))).Push(gtx.Ops).Pop()
		gtx.Constraints = layout.Constraints{Max: image.Pt(size.X-gtx.Dp(4), gtx.Constraints.Max.Y)}
		d := column(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !named {
					return layout.Dimensions{}
				}
				return t.strong(label, white, it.name)(gtx)
			}),
			layout.Rigid(t.text(small, regular, mist, it.taken())))
		return layout.Dimensions{Size: image.Pt(size.X, size.Y+d.Size.Y+gtx.Dp(8))}
	})
}

// layoutViewer shows one screenshot as large as the window allows.
func (s *shots) layoutViewer(gtx layout.Context, a *App) {
	t, size := a.theme, gtx.Constraints.Max
	s.match(a)
	at := slices.IndexFunc(s.shown, func(it *shotItem) bool { return it.Path == s.open })
	close := func() {
		s.open = ""
		a.enter.from(18)
		gtx.Execute(op.InvalidateCmd{})
	}
	if at < 0 || s.done.Clicked(gtx) {
		close()
		return
	}
	step := 0
	if s.prev.Clicked(gtx) {
		step = -1
	}
	if s.next.Clicked(gtx) {
		step = 1
	}
	switch pressed(gtx, key.NameLeftArrow, key.NameRightArrow, key.NameEscape, key.NameDeleteForward) {
	case key.NameLeftArrow:
		step = -1
	case key.NameRightArrow:
		step = 1
	case key.NameEscape:
		close()
		return
	case key.NameDeleteForward:
		s.confirmTrash(a, at)
	}
	if to := at + step; step != 0 && to >= 0 && to < len(s.shown) {
		at = to
		s.open = s.shown[at].Path
	}
	it := s.shown[at]
	if s.file.Clicked(gtx) {
		a.open(it.Path)
	}
	if s.folder.Clicked(gtx) {
		a.open(filepath.Dir(it.Path))
	}
	if s.trash.Clicked(gtx) {
		s.confirmTrash(a, at)
	}

	fill(gtx, alpha(hollow, 0xd0), image.Rectangle{Max: size})
	bar := gtx.Dp(72)
	p := a.shot(it.Path, fullSide)
	if p == nil {
		p = a.shot(it.Path, tileSide) // until the large one is ready
	}
	if p != nil {
		contain(gtx, p.img, image.Rect(gtx.Dp(24), gtx.Dp(24), size.X-gtx.Dp(24), size.Y-bar))
	}
	button := func(c *clickable, ic *icon, name string, on bool, to layout.Direction) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !on {
				gtx = gtx.Disabled()
			}
			return t.iconButtonAt(shrinkTo(gtx), c, ic, name, to)
		})
	}
	within(gtx, image.Rect(0, size.Y-bar, size.X, size.Y), pad(0, 24, func(gtx layout.Context) layout.Dimensions {
		// The row takes the height of its tallest child, centred in the bar.
		m := op.Record(gtx.Ops)
		full := gtx.Constraints.Max.Y
		gtx.Constraints.Min.Y = 0
		d := row(gtx,
			button(&s.prev, &iconBack, lang.T("Previous screenshot"), at > 0, layout.NW), gap(6),
			button(&s.next, &iconNext, lang.T("Next screenshot"), at < len(s.shown)-1, layout.NW), gap(18),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return column(gtx, layout.Rigid(t.strong(label, white, it.name)), layout.Rigid(t.text(small, regular, mist, it.taken())))
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.button(shrinkTo(gtx), &s.file, stone, &iconPicture, lang.T("Open"))
			}), gap(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.button(shrinkTo(gtx), &s.folder, stone, &iconFolder, lang.T("Show in folder"))
			}), gap(6),
			button(&s.trash, &iconTrash, lang.T("Move to trash"), true, layout.NE), gap(18),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.button(shrinkTo(gtx), &s.done, stone, &iconClose, lang.T("Close"))
			}))
		call := m.Stop()
		defer op.Offset(image.Pt(0, (full-d.Size.Y)/2)).Push(gtx.Ops).Pop()
		call.Add(gtx.Ops)
		return d
	}))
}

func (s *shots) confirmTrash(a *App, at int) {
	it := s.shown[at]
	a.ask(lang.T("Move this screenshot to the trash?"), lang.T("You can put it back from the trash, which is in Settings under Files."),
		lang.T("Keep it"), lang.T("Move to trash"), func() {
			if err := a.dir.TrashFile(it.Path); err != nil {
				a.fail(lang.T("Could not move the screenshot to the trash. %s", err.Error()))
				return
			}
			a.turn(&s.turn) // what is being read may still have it
			s.items = slices.DeleteFunc(s.items, func(o *shotItem) bool { return o == it })
			// Carry on with the neighbour that takes its place.
			if s.match(a); len(s.shown) > 0 {
				s.open = s.shown[min(at, len(s.shown)-1)].Path
			} else {
				s.open = ""
			}
		})
}

// contain draws a whole picture as large as fits in r, centred.
func contain(gtx layout.Context, img paint.ImageOp, r image.Rectangle) {
	src := layout.FPt(img.Size())
	scale := min(float32(r.Dx())/src.X, float32(r.Dy())/src.Y)
	if scale <= 0 {
		return
	}
	w := src.Mul(scale)
	at := layout.FPt(r.Min).Add(layout.FPt(r.Size()).Sub(w).Mul(0.5))
	edge := image.Rectangle{Min: at.Round(), Max: at.Add(w).Round()}
	fill(gtx, hollow, edge.Inset(-gtx.Dp(px)))
	defer clip.Rect(edge).Push(gtx.Ops).Pop()
	defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(scale, scale)).Offset(at)).Push(gtx.Ops).Pop()
	img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}
