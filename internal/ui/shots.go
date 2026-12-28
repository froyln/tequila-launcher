package ui

import (
	"errors"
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
)

// shots is the page with the screenshots of every instance.
type shots struct {
	items  []*shotItem // grouped by instance, the one played last first
	loaded bool
	search widget.Editor
	list   widget.List
	shown  []*shotItem // those matching the search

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

// match collects the screenshots of instances matching the search.
func (s *shots) match() {
	text := strings.ToLower(strings.TrimSpace(s.search.Text()))
	s.shown = s.shown[:0]
	for _, it := range s.items {
		if strings.Contains(strings.ToLower(it.name), text) {
			s.shown = append(s.shown, it)
		}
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
		return nil, errors.New("the screenshot has an unreasonable size")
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

func (a *App) shot(path string, large bool) *picture {
	name, size := "small "+path, image.Pt(384, 216)
	if large {
		name, size = "large "+path, image.Pt(1600, 900)
	}
	return a.local.get(name, func() (image.Image, error) { return loadShot(path, size, !large) })
}

func (s *shots) layout(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	s.search.SingleLine = true
	if changed(gtx, &s.search) {
		s.list.Position = layout.Position{}
	}
	s.match()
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
				return row(gtx, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return t.input(gtx, &s.search, &iconSearch, "Search by instance")
				}), gap(12))
			}),
			gap(16),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				switch {
				case !s.loaded:
					return layout.Dimensions{Size: gtx.Constraints.Max}
				case len(s.items) == 0:
					return t.message(gtx, "No screenshots yet", "Press F2 in the game to take one. Those of all your instances show up here.", nil)
				case len(s.shown) == 0:
					return t.message(gtx, "No screenshots found", "No instance with that name has any.", nil)
				}
				return s.grid(gtx, a)
			}))
	})
}

// grid shows a heading per instance with its screenshots below.
func (s *shots) grid(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	space := gtx.Dp(10)
	cols := max(gtx.Constraints.Max.X/(gtx.Dp(200)+space), 1)
	w := gtx.Constraints.Max.X/cols - space
	type line struct {
		name  string
		count int
		items []*shotItem
	}
	var lines []line
	for rest := s.shown; len(rest) > 0; {
		n := slices.IndexFunc(rest, func(it *shotItem) bool { return it.Instance != rest[0].Instance })
		if n < 0 {
			n = len(rest)
		}
		lines = append(lines, line{name: rest[0].name, count: n})
		for some := range slices.Chunk(rest[:n], cols) {
			lines = append(lines, line{items: some})
		}
		rest = rest[n:]
	}
	return t.list(gtx, &s.list, len(lines), func(gtx layout.Context, i int) layout.Dimensions {
		ln := lines[i]
		if ln.items == nil {
			return pad(6, 0, func(gtx layout.Context) layout.Dimensions {
				return row(gtx, layout.Rigid(t.pixel(24, white, ln.name)), gap(10), layout.Rigid(t.lit(small, mist, strconv.Itoa(ln.count))))
			})(gtx)
		}
		return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, len(ln.items))
			for i, it := range ln.items {
				children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.tile(gtx, a, it, image.Pt(w, w*9/16))
				})
			}
			return layout.Flex{Gap: space}.Layout(gtx, children...)
		})
	})
}

func (it *shotItem) taken() string { return it.Taken.Format("2 Jan 2006, 15:04") }

func (s *shots) tile(gtx layout.Context, a *App, it *shotItem, size image.Point) layout.Dimensions {
	return it.click.layout(gtx, "Screenshot from "+it.taken(), func(gtx layout.Context) layout.Dimensions {
		box := image.Rectangle{Max: size}
		fill(gtx, obsidian, box)
		if p := a.shot(it.Path, false); p != nil {
			cover(gtx, p.img, size)
		}
		edge := hollow
		if it.click.Hovered() {
			edge = white
			fade(gtx, alpha(hollow, 0xe0), box, image.Pt(0, size.Y), image.Pt(0, size.Y/2))
			gtx.Constraints = layout.Exact(size)
			layout.SW.Layout(gtx, pad(6, 10, a.theme.lit(small, white, it.taken())))
		}
		frame(gtx, edge, box, gtx.Dp(px))
		return layout.Dimensions{Size: size}
	})
}

// layoutViewer shows one screenshot as large as the window allows.
func (s *shots) layoutViewer(gtx layout.Context, a *App) {
	t, size := a.theme, gtx.Constraints.Max
	s.match()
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
	p := a.shot(it.Path, true)
	if p == nil {
		p = a.shot(it.Path, false) // until the large one is ready
	}
	if p != nil {
		contain(gtx, p.img, image.Rect(gtx.Dp(24), gtx.Dp(24), size.X-gtx.Dp(24), size.Y-bar))
	}
	button := func(c *clickable, ic *icon, name string, on bool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !on {
				gtx = gtx.Disabled()
			}
			return t.iconButton(shrinkTo(gtx), c, ic, name)
		})
	}
	within(gtx, image.Rect(0, size.Y-bar, size.X, size.Y), pad(0, 24, func(gtx layout.Context) layout.Dimensions {
		// The row takes the height of its tallest child, centred in the bar.
		m := op.Record(gtx.Ops)
		full := gtx.Constraints.Max.Y
		gtx.Constraints.Min.Y = 0
		d := row(gtx,
			button(&s.prev, &iconBack, "Previous screenshot", at > 0), gap(6),
			button(&s.next, &iconNext, "Next screenshot", at < len(s.shown)-1), gap(18),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return column(gtx, layout.Rigid(t.pixel(label, white, it.name)), layout.Rigid(t.text(small, regular, mist, it.taken())))
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.button(shrinkTo(gtx), &s.file, stone, &iconPicture, "Open")
			}), gap(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.button(shrinkTo(gtx), &s.folder, stone, &iconFolder, "Show in folder")
			}), gap(6),
			button(&s.trash, &iconTrash, "Move to trash", true), gap(18),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return t.button(shrinkTo(gtx), &s.done, gold, &iconClose, "Close")
			}))
		call := m.Stop()
		defer op.Offset(image.Pt(0, (full-d.Size.Y)/2)).Push(gtx.Ops).Pop()
		call.Add(gtx.Ops)
		return d
	}))
}

func (s *shots) confirmTrash(a *App, at int) {
	it := s.shown[at]
	a.ask("Move this screenshot to the trash?", "You can still get it back from the trash folder in the launcher's data folder.",
		"Keep it", "Move to trash", func() {
			if err := a.dir.TrashFile(it.Path); err != nil {
				a.fail("Could not move the screenshot to the trash. " + err.Error())
				return
			}
			s.items = slices.DeleteFunc(s.items, func(o *shotItem) bool { return o == it })
			// Carry on with the neighbour that takes its place.
			if s.match(); len(s.shown) > 0 {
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
