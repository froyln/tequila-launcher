package ui

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op/paint"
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
	tile  paint.ImageOp // stands in for a missing icon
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
			items[i] = &projectItem{Project: p, tile: newTile(p.ID)}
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
			return layout.Inset{Top: 20, Left: 16, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return column(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.header(gtx, "Discover", layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return d.kind.layout(gtx, t, "Mods", "Modpacks")
						}), gap(12))
					}),
					gap(12),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: 8, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return t.input(gtx, &d.query, &iconSearch, "Search Modrinth")
						})
					}),
					gap(12),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return d.results(gtx, a) }),
				)
			})
		}),
	}
	if d.project != nil {
		children = append(children, a.sidePanel(320, func(gtx layout.Context) layout.Dimensions {
			return d.details(gtx, a)
		}))
	}
	return layout.Flex{}.Layout(gtx, children...)
}

func (d *discover) results(gtx layout.Context, a *App) layout.Dimensions {
	t := a.theme
	retry := func(gtx layout.Context) layout.Dimensions { return t.button(gtx, &d.retry, plain, nil, "Try again") }
	if len(d.hits) == 0 {
		switch {
		case d.err != nil:
			return t.message(gtx, "The search did not work", d.err.Error(), retry)
		case d.loading:
			return t.message(gtx, "Searching Modrinth", "This usually takes a moment.", nil)
		}
		return t.message(gtx, "Nothing found", "Check the spelling, or try fewer words.", nil)
	}
	if d.list.Position.First+d.list.Position.Count >= len(d.hits)-5 && len(d.hits) < d.total && !d.loading && d.err == nil {
		d.search(a, true, 0)
	}
	n := len(d.hits)
	if d.err != nil {
		n++ // a last row explaining why the list ends here
	}
	return t.list(gtx, &d.list, n, func(gtx layout.Context, i int) layout.Dimensions {
		if i == len(d.hits) {
			return pad(12, 8, func(gtx layout.Context) layout.Dimensions {
				return row(gtx, layout.Flexed(1, t.lines(2, body, regular, clay, d.err.Error())), gap(12), layout.Rigid(retry))
			})(gtx)
		}
		p := d.hits[i]
		return t.listRow(gtx, &p.click, p.Title, p == d.project, func(gtx layout.Context) layout.Dimensions {
			return row(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return d.icon(gtx, a, p, gtx.Dp(48)) }),
				gap(12),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return column(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
								layout.Rigid(t.text(body, semibold, salt, p.Title)), gap(8),
								layout.Flexed(1, t.text(small, regular, ash, "by "+p.Author)))
						}),
						layout.Rigid(t.text(body, regular, ash, p.Description)))
				}),
				gap(16),
				layout.Rigid(width(104, t.text(small, regular, ash, count(p.Downloads)+" downloads"))),
			)
		})
	})
}

func (d *discover) icon(gtx layout.Context, a *App, p *projectItem, size int) layout.Dimensions {
	if img, ok := a.icons.get(p.IconURL); ok {
		return drawImage(gtx, img, size)
	}
	return drawTile(gtx, p.tile, size)
}

func (d *discover) details(gtx layout.Context, a *App) layout.Dimensions {
	t, p := a.theme, d.project
	return column(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Spacing: layout.SpaceBetween}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return d.icon(gtx, a, p, gtx.Dp(64)) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.iconButton(gtx, &d.close, &iconClose, "Close details", false)
				}))
		}),
		gap(12),
		layout.Rigid(t.lines(2, heading, semibold, salt, p.Title)),
		gap(4),
		layout.Rigid(t.lines(4, body, regular, ash, p.Description)),
		gap(14),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.button(gtx, &d.page, plain, nil, "View on Modrinth")
		}),
		gap(18),
		layout.Rigid(t.text(body, semibold, salt, "Versions")),
		gap(6),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch {
			case d.versionsBusy:
				return t.text(body, regular, ash, "Loading versions")(gtx)
			case d.versionsErr != nil:
				return column(gtx,
					layout.Rigid(t.lines(0, body, regular, clay, d.versionsErr.Error())), gap(10),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return t.button(gtx, &d.versionsRetry, plain, nil, "Try again")
					}))
			case len(d.versions) == 0:
				return t.lines(0, body, regular, ash, "This project has not published any versions.")(gtx)
			}
			return t.list(gtx, &d.versionList, len(d.versions), func(gtx layout.Context, i int) layout.Dimensions {
				v := d.versions[i]
				return pad(7, 0, func(gtx layout.Context) layout.Dimensions {
					return column(gtx,
						layout.Rigid(t.text(body, medium, salt, v.Name)),
						layout.Rigid(t.text(small, regular, ash, support(v))),
						layout.Rigid(t.text(small, regular, ash, release(v))))
				})(gtx)
			})
		}),
	)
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
