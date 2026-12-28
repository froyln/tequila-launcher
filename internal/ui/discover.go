package ui

import (
	"context"
	"fmt"
	"image"
	"net/url"
	"slices"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/modrinth"
)

const pageSize = 30

// discover searches Modrinth and shows the versions of the chosen project.
type discover struct {
	client modrinth.Client
	opened bool
	query  widget.Editor
	kind   choice
	list   widget.List
	retry  clickable

	hits    []*projectItem
	total   int
	err     error
	loading bool
	cancel  context.CancelFunc

	project        *projectItem
	versions       []modrinth.Version
	versionsErr    error
	versionsBusy   bool
	versionsCancel context.CancelFunc
	versionList    widget.List
	page, close    clickable
	versionsRetry  clickable
}

type projectItem struct {
	modrinth.Project
	click clickable
}

// search starts a new search, or loads the next page when more is set. A
// search already running is abandoned.
func (d *discover) search(a *App, more bool, delay time.Duration) {
	if d.cancel != nil {
		d.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel, d.loading, d.err = cancel, true, nil
	q := modrinth.Query{Text: strings.TrimSpace(d.query.Text()), Type: modrinth.Mod, Limit: pageSize}
	if d.kind.index == 1 {
		q.Type = modrinth.Modpack
	}
	if more {
		q.Offset = len(d.hits)
	}
	a.async(func() func() {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil
		}
		r, err := d.client.Search(ctx, q)
		items := make([]*projectItem, len(r.Hits))
		for i, p := range r.Hits {
			items[i] = &projectItem{Project: p}
		}
		return func() {
			if ctx.Err() != nil {
				return // a newer search has replaced this one
			}
			d.loading, d.err = false, err
			if err != nil {
				return
			}
			d.total = r.Total
			if more {
				d.hits = append(d.hits, items...)
				if len(items) == 0 {
					d.total = len(d.hits)
				}
				return
			}
			d.hits = items
			d.list.Position = layout.Position{}
		}
	})
}

func (d *discover) show(a *App, p *projectItem) {
	if d.versionsCancel != nil {
		d.versionsCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.versionsCancel = cancel
	d.project, d.versions, d.versionsErr, d.versionsBusy = p, nil, nil, true
	d.versionList.Position = layout.Position{}
	a.async(func() func() {
		v, err := d.client.Versions(ctx, p.ID, "", "")
		return func() {
			if ctx.Err() == nil {
				d.versions, d.versionsErr, d.versionsBusy = v, err, false
			}
		}
	})
}

func (d *discover) update(gtx layout.Context, a *App) {
	if !d.opened {
		d.opened = true
		d.query.SingleLine = true
		d.search(a, false, 0)
	}
	if d.kind.update(gtx, 2) {
		d.hits, d.project = nil, nil
		d.search(a, false, 0)
	}
	if changed(gtx, &d.query) {
		d.search(a, false, 250*time.Millisecond) // wait for a pause in typing
	}
	if d.retry.Clicked(gtx) {
		d.search(a, len(d.hits) > 0, 0)
	}
	for _, p := range d.hits {
		if p.click.Clicked(gtx) {
			d.show(a, p)
		}
	}
	if d.project != nil {
		if d.page.Clicked(gtx) {
			a.open("https://modrinth.com/" + url.PathEscape(d.project.Type) + "/" + url.PathEscape(d.project.Slug))
		}
		if d.versionsRetry.Clicked(gtx) {
			d.show(a, d.project)
		}
		if d.close.Clicked(gtx) {
			d.project = nil
		}
	}
}

func (d *discover) layout(gtx layout.Context, a *App) layout.Dimensions {
	d.update(gtx, a)
	t := a.theme
	children := []layout.FlexChild{
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 14, Left: 32, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return column(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.header(gtx, "Discover", layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return d.kind.layout(gtx, t, "Mods", "Modpacks")
						}), gap(12))
					}),
					gap(10),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return t.input(gtx, &d.query, &iconSearch, "Search Modrinth")
						})
					}),
					gap(14),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return d.results(gtx, a) }),
				)
			})
		}),
	}
	if d.project != nil {
		children = append(children, layout.Rigid(width(360, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
			return layout.Inset{Top: 14, Right: 24, Bottom: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return panel(gtx, func(gtx layout.Context) layout.Dimensions { return d.details(gtx, a) })
			})
		})))
	}
	return layout.Flex{}.Layout(gtx, children...)
}

func (d *discover) results(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	retry := func(gtx layout.Context) layout.Dimensions { return t.button(gtx, &d.retry, stone, nil, "Try again") }
	if len(d.hits) == 0 {
		switch {
		case d.err != nil:
			return t.message(gtx, "The search did not work", d.err.Error(), retry)
		case d.loading:
			return t.message(gtx, "Searching Modrinth", "This usually takes a moment.", nil)
		}
		return t.message(gtx, "Nothing found", "Check the spelling, or try fewer words.", nil)
	}
	children := []layout.FlexChild{
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			dims := t.grid(gtx, &d.list, len(d.hits), 236, func(gtx layout.Context, i int) layout.Dimensions {
				return d.card(gtx, a, d.hits[i])
			})
			if !d.list.Position.BeforeEnd && len(d.hits) < d.total && !d.loading && d.err == nil {
				d.search(a, true, 0)
			}
			return dims
		}),
	}
	if d.err != nil {
		children = append(children, layout.Rigid(pad(10, 0, func(gtx layout.Context) layout.Dimensions {
			return row(gtx, layout.Flexed(1, t.lines(2, body, regular, blush, d.err.Error())), gap(12), layout.Rigid(retry), gap(12))
		})))
	}
	return column(gtx, children...)
}

var (
	bannerPixels = image.Pt(400, 200)
	iconPixels   = image.Pt(96, 96)
)

// banner draws the project's own picture. Projects without one get their icon
// blown up into large pixels.
func (d *discover) banner(gtx layout.Context, a *App, p *projectItem, size image.Point) {
	c := rgb(p.Color)
	if p.Color == 0 {
		c = pebble
	}
	fill(gtx, shift(c, -0.45), image.Rectangle{Max: size})
	url := p.Featured
	if url == "" && len(p.Gallery) > 0 {
		url = p.Gallery[0]
	}
	if pic := a.remote(url, bannerPixels); pic != nil {
		cover(gtx, pic.img, size)
	} else if pic := a.remote(p.IconURL, iconPixels); pic != nil {
		cover(gtx, pic.mini, size)
		fill(gtx, alpha(hollow, 0x50), image.Rectangle{Max: size})
	}
}

func (d *discover) icon(gtx layout.Context, a *App, p *projectItem, side int) layout.Dimensions {
	w := gtx.Dp(px)
	size := image.Pt(side, side)
	fill(gtx, hollow, image.Rectangle{Max: size})
	in := image.Rectangle{Max: size}.Inset(w)
	defer op.Offset(in.Min).Push(gtx.Ops).Pop()
	if pic := a.remote(p.IconURL, iconPixels); pic != nil {
		cover(gtx, pic.img, in.Size())
	} else {
		fill(gtx, rgb(p.Color), image.Rectangle{Max: in.Size()})
	}
	return layout.Dimensions{Size: size}
}

func (d *discover) card(gtx layout.Context, a *App, p *projectItem) layout.Dimensions {
	t := a.theme
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(222))
	return p.click.layout(gtx, p.Title, func(gtx layout.Context) layout.Dimensions {
		all := image.Rectangle{Max: size}
		fill(gtx, obsidian, all)
		art := image.Pt(size.X, gtx.Dp(104))
		d.banner(gtx, a, p, art)
		off := op.Offset(image.Pt(gtx.Dp(12), art.Y-gtx.Dp(32))).Push(gtx.Ops)
		d.icon(gtx, a, p, gtx.Dp(52))
		off.Pop()

		gtx.Constraints = layout.Exact(image.Pt(size.X, size.Y-art.Y))
		off = op.Offset(image.Pt(0, art.Y)).Push(gtx.Ops)
		layout.Inset{Left: 12, Right: 12, Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.E.Layout(gtx, t.text(small, regular, mist, count(p.Downloads)+" downloads"))
				}),
				gap(6),
				layout.Rigid(t.pixel(24, white, p.Title)),
				gap(1),
				layout.Rigid(t.lines(2, small, regular, mist, p.Description)))
		})
		off.Pop()
		edge := hollow
		if p == d.project {
			edge = gold
		} else if p.click.Hovered() {
			edge = white
		}
		frame(gtx, edge, all, gtx.Dp(px))
		return layout.Dimensions{Size: size}
	})
}

func (d *discover) details(gtx layout.Context, a *App) layout.Dimensions {
	t, p := a.theme, d.project
	return column(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(132))
			d.banner(gtx, a, p, size)
			fade(gtx, obsidian, image.Rectangle{Max: size}, image.Pt(0, size.Y), image.Pt(0, size.Y/2))
			gtx.Constraints = layout.Exact(size)
			layout.NE.Layout(gtx, pad(10, 10, func(gtx layout.Context) layout.Dimensions {
				return t.iconButton(gtx, &d.close, &iconClose, "Close details")
			}))
			return layout.Dimensions{Size: size}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 18, Right: 14, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return column(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return row(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return d.icon(gtx, a, p, gtx.Dp(56)) }),
							gap(12),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return column(gtx,
									layout.Rigid(t.pixels(2, heading, white, p.Title)),
									layout.Rigid(t.text(small, regular, mist, "by "+p.Author)))
							}))
					}),
					gap(10),
					layout.Rigid(t.lines(4, body, regular, mist, p.Description)),
					gap(14),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = 0
						return t.button(gtx, &d.page, stone, nil, "View on Modrinth")
					}),
					gap(16),
					layout.Rigid(t.pixel(24, white, "Versions")),
					gap(4),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return d.versionRows(gtx, a) }),
				)
			})
		}),
	)
}

func (d *discover) versionRows(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	switch {
	case d.versionsBusy:
		return t.text(body, regular, mist, "Loading versions")(gtx)
	case d.versionsErr != nil:
		return column(gtx,
			layout.Rigid(t.lines(0, body, regular, blush, d.versionsErr.Error())), gap(10),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = 0
				return t.button(gtx, &d.versionsRetry, stone, nil, "Try again")
			}))
	case len(d.versions) == 0:
		return t.lines(0, body, regular, mist, "This project has not published any versions.")(gtx)
	}
	return t.list(gtx, &d.versionList, len(d.versions), func(gtx layout.Context, i int) layout.Dimensions {
		v := d.versions[i]
		return pad(6, 0, func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Rigid(t.text(body, medium, white, v.Name)),
				layout.Rigid(t.text(small, regular, mist, support(v))),
				layout.Rigid(t.text(small, regular, mist, release(v))))
		})(gtx)
	})
}

// support describes what a version runs on, such as "Fabric, Quilt for 1.21 to 1.21.4".
func support(v modrinth.Version) string {
	var loaders []string
	for _, l := range v.Loaders {
		if slices.Contains(core.Loaders, core.Loader(l)) {
			loaders = append(loaders, core.Loader(l).String())
		}
	}
	games := "any version"
	switch n := len(v.GameVersions); {
	case n == 1:
		games = v.GameVersions[0]
	case n > 1:
		games = v.GameVersions[0] + " to " + v.GameVersions[n-1]
	}
	if len(loaders) == 0 {
		return "Minecraft " + games
	}
	return strings.Join(loaders, ", ") + " for " + games
}

func release(v modrinth.Version) string {
	s := v.Published.Local().Format("2 Jan 2006")
	if f, ok := v.PrimaryFile(); ok {
		s = fmt.Sprintf("%s, %.1f MB", s, float64(f.Size)/1e6)
	}
	if v.Channel != "release" && v.Channel != "" {
		s += ", " + v.Channel
	}
	return s
}

func count(n int) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}
