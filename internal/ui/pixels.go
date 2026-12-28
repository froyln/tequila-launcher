package ui

import (
	"hash/fnv"
	"image"
	"image/color"
	"math/rand/v2"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// icon is a 12 by 12 pixel drawing. '#' is a filled pixel.
type icon [12]string

var (
	iconAgave = icon{
		".....##.....",
		".....##.....",
		".#...##...#.",
		".##..##..##.",
		"..##.##.##..",
		"#.##.##.##.#",
		"##.######.##",
		".##.####.##.",
		"..########..",
		"...######...",
		"....####....",
		"............",
	}
	iconLibrary = icon{
		"............",
		".####..####.",
		".####..####.",
		".####..####.",
		".####..####.",
		"............",
		"............",
		".####..####.",
		".####..####.",
		".####..####.",
		".####..####.",
		"............",
	}
	iconSearch = icon{
		"............",
		"...####.....",
		"..##..##....",
		".##....##...",
		".#......#...",
		".#......#...",
		".##....##...",
		"..##..##....",
		"...######...",
		"........##..",
		".........##.",
		"............",
	}
	iconSettings = icon{
		"............",
		"...##.......",
		"##.##.######",
		"...##.......",
		"............",
		".......##...",
		"######.##.##",
		".......##...",
		"............",
		"..##........",
		"#.##.#######",
		"..##........",
	}
	iconList = icon{
		"............",
		".##.#######.",
		".##.#######.",
		"............",
		"............",
		".##.#######.",
		".##.#######.",
		"............",
		"............",
		".##.#######.",
		".##.#######.",
		"............",
	}
	iconPlus = icon{
		"............",
		".....##.....",
		".....##.....",
		".....##.....",
		".....##.....",
		".##########.",
		".##########.",
		".....##.....",
		".....##.....",
		".....##.....",
		".....##.....",
		"............",
	}
	iconMinus = icon{5: ".##########.", 6: ".##########."}
	iconCheck = icon{
		"............",
		"............",
		"..........#.",
		".........##.",
		"........##..",
		".#.....##...",
		".##...##....",
		"..##.##.....",
		"...###......",
		"....#.......",
		"............",
		"............",
	}
	iconClose = icon{
		"............",
		".##......##.",
		".###....###.",
		"..###..###..",
		"...######...",
		"....####....",
		"....####....",
		"...######...",
		"..###..###..",
		".###....###.",
		".##......##.",
		"............",
	}
)

// layout draws the icon with whole screen pixels, so it is always sharp.
func (ic *icon) layout(size unit.Dp, c color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		px := max(gtx.Dp(size)/len(ic), 1)
		var p clip.Path
		p.Begin(gtx.Ops)
		for y, line := range ic {
			for x := 0; x < len(line); x++ {
				start := x
				for x < len(line) && line[x] == '#' {
					x++
				}
				if x == start {
					continue
				}
				l, r := float32(start*px), float32(x*px)
				t, b := float32(y*px), float32((y+1)*px)
				p.MoveTo(f32.Pt(l, t))
				p.LineTo(f32.Pt(r, t))
				p.LineTo(f32.Pt(r, b))
				p.LineTo(f32.Pt(l, b))
				p.Close()
			}
		}
		paint.FillShape(gtx.Ops, c, clip.Outline{Path: p.End()}.Op())
		return layout.Dimensions{Size: image.Pt(px*len(ic), px*len(ic))}
	}
}

const tileSize = 16

// Glazes used on Talavera tiles.
var glazes = []color.NRGBA{
	rgb(0x2b4c9b), // cobalt
	rgb(0xeda93b), // marigold
	rgb(0x3b8a68), // copper green
	rgb(0xc4512f), // clay
	rgb(0x6fb0d2), // pale blue
}

// newTile paints a small symmetric tile in the style of Talavera pottery. The
// same seed always gives the same tile, so each instance has its own picture
// without any image being downloaded or stored.
func newTile(seed string) paint.ImageOp {
	h := fnv.New64a()
	h.Write([]byte(seed))
	rng := rand.New(rand.NewPCG(h.Sum64(), 0))

	pick := rng.Perm(len(glazes))
	ground := rgb(0xf4ead2) // tin glaze
	a, b, c := glazes[pick[0]], glazes[pick[1]], glazes[pick[2]]
	if rng.IntN(3) == 0 {
		ground, a = a, ground
	}
	corner := 3 + rng.IntN(4)
	diamond := 3 + rng.IntN(4)
	petal := 4 + rng.IntN(3)
	thick := rng.IntN(2)
	diagonal, border := rng.IntN(2) == 0, rng.IntN(2) == 0

	const half = tileSize / 2
	img := image.NewRGBA(image.Rect(0, 0, tileSize, tileSize))
	for y := range half {
		for x := range half {
			// x and y count outwards from the centre, and every rule treats
			// them alike, which gives the tile its eightfold symmetry.
			lo, hi := min(x, y), max(x, y)
			cx, cy := half-1-x, half-1-y
			col := ground
			if d := cx*cx + cy*cy; d < corner*corner {
				col = a
				if d < (corner-2)*(corner-2) {
					col = b
				}
			}
			if border && hi == half-1 {
				col = a
			}
			if x+y < diamond {
				col = b
			}
			if diagonal && hi-lo <= thick && hi < petal || !diagonal && lo <= thick && hi < petal+1 {
				col = c
			}
			if hi < 1+thick {
				col = ground
			}
			for _, p := range [4]image.Point{
				{half + x, half + y}, {half - 1 - x, half + y},
				{half + x, half - 1 - y}, {half - 1 - x, half - 1 - y},
			} {
				img.Set(p.X, p.Y, col)
			}
		}
	}
	t := paint.NewImageOp(img)
	t.Filter = paint.FilterNearest
	return t
}

// drawTile draws a tile at most size pixels wide, using whole pixels only.
func drawTile(gtx layout.Context, t paint.ImageOp, size int) layout.Dimensions {
	return drawImage(gtx, t, max(size/tileSize, 1)*tileSize)
}

func drawImage(gtx layout.Context, img paint.ImageOp, size int) layout.Dimensions {
	defer clip.Rect{Max: image.Pt(size, size)}.Push(gtx.Ops).Pop()
	src := img.Size()
	scale := f32.Pt(float32(size)/float32(src.X), float32(size)/float32(src.Y))
	defer op.Affine(f32.AffineId().Scale(f32.Point{}, scale)).Push(gtx.Ops).Pop()
	img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(size, size)}
}
