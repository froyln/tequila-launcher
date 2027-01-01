package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/x/explorer"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/scene"
	"github.com/froyln/tequila-launcher/internal/web"
)

// pictures loads images in the background and keeps the most recently used
// ones, up to a number of bytes.
type pictures struct {
	app     *App
	workers int // how many may load at once
	budget  int

	items   map[string]*picture
	bytes   int
	frame   int
	loading int
}

type picture struct {
	img   paint.ImageOp
	pix   *image.RGBA // the same
	fits  []fit
	soft  *image.RGBA // out of focus and tiny, for the backdrop
	ready bool
	bad   bool // could not be loaded
	bytes int
	used  int // last frame that asked for it
}

func (c *pictures) nextFrame() { c.frame++ }

// get returns the picture called name, starting load if there is none yet.
// It returns nil until the picture is ready. With soft there is also a version
// out of focus.
func (c *pictures) get(name string, soft bool, load func() (image.Image, error)) *picture {
	if p := c.items[name]; p != nil {
		p.used = c.frame
		if p.ready {
			return p
		}
		return nil
	}
	if c.loading >= c.workers {
		return nil // asked again in the frame after a load finishes
	}
	if c.items == nil {
		c.items = map[string]*picture{}
	}
	c.items[name] = &picture{used: c.frame}
	c.loading++
	c.app.async(func() func() {
		img, err := load()
		p := &picture{ready: true}
		if err == nil {
			b := img.Bounds()
			pix, ok := img.(*image.RGBA)
			if !ok || b.Min != (image.Point{}) {
				pix = image.NewRGBA(image.Rectangle{Max: b.Size()})
				draw.Draw(pix, pix.Rect, img, b.Min, draw.Src)
			}
			p.img, p.pix, p.bytes = paint.NewImageOp(pix), pix, len(pix.Pix)
			if soft {
				p.soft = image.NewRGBA(image.Rect(0, 0, 40, 22))
				draw.BiLinear.Scale(p.soft, p.soft.Rect, pix, pix.Rect, draw.Src, nil)
			}
		}
		return func() {
			c.loading--
			if err != nil {
				// The entry stays, so it is not requested over and over.
				if p := c.items[name]; p != nil {
					p.bad = true
				}
				return
			}
			p.used = c.frame
			c.items[name] = p
			c.bytes += p.bytes
			c.trim()
		}
	})
	return nil
}

// fit is a picture in the very size and shape that it is shown in.
type fit struct {
	shape clip.RRect
	focus float32
	img   paint.ImageOp
}

// draw fills a shape with the picture. Gio needs a pass over the whole area for
// every picture that it scales, and another one to cut it into shape. So both
// are done here, once, and what is left for each frame is to copy a rectangle.
func (p *picture) draw(gtx layout.Context, shape clip.RRect, focus float32) {
	at, size := shape.Rect.Min, shape.Rect.Size()
	shape.Rect = image.Rectangle{Max: size}
	defer op.Offset(at).Push(gtx.Ops).Pop()
	for _, f := range p.fits {
		if f.shape == shape && f.focus == focus {
			f.img.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			return
		}
	}
	// While the window is being resized every frame would need new ones, and one
	// that is larger than the picture would only take memory.
	resized, _ := gtx.Values["resized"].(time.Time)
	wait := resized.Add(settled).Sub(gtx.Now)
	if len(p.fits) == 0 {
		wait = 0 // a window also gets its size in steps when it opens
	}
	if area := size.X * size.Y; area < 1 || area > min(p.pix.Rect.Dx()*p.pix.Rect.Dy(), largeFit) || wait > 0 {
		if wait > 0 {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(wait)})
		}
		defer outline(shape).Push(gtx.Ops).Pop()
		coverAt(gtx, p.img, size, focus)
		return
	}
	if len(p.fits) == 3 { // a tile, the panel, and the tile while there is no panel
		p.fits = slices.Delete(p.fits, 0, 1)
	}
	p.fits = append(p.fits, fit{shape, focus, paint.NewImageOp(fitted(p.pix, shape, focus))})
	f := p.fits[len(p.fits)-1]
	f.img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// largeFit is the area from which a picture is left to the graphics card.
const largeFit = 1 << 18

// settled is how long the window has to keep its size.
const settled = 150 * time.Millisecond

// fitted scales and crops a picture as coverAt does, and makes its corners clear.
func fitted(src *image.RGBA, shape clip.RRect, focus float32) *image.RGBA {
	size, whole := shape.Rect.Size(), src.Rect.Size()
	w, h := float32(whole.X), float32(whole.Y)
	scale := max(float32(size.X)/w, float32(size.Y)/h)
	part := f32.Pt(float32(size.X)/scale, float32(size.Y)/scale)
	left := min(max(w*focus-part.X/2, 0), w-part.X)
	top := (h - part.Y) / 2
	dst := image.NewRGBA(image.Rectangle{Max: size})
	from := image.Rect(int(left+0.5), int(top+0.5), int(left+part.X+0.5), int(top+part.Y+0.5)).Intersect(src.Rect)
	draw.BiLinear.Scale(dst, dst.Rect, src, from, draw.Src, nil)
	corner := func(r int, right, bottom bool) {
		r = min(r, size.X, size.Y)
		for y := range r {
			for x := range r {
				dx, dy := float64(r)-float64(x)-0.5, float64(r)-float64(y)-0.5
				seen := min(float64(r)-math.Hypot(dx, dy)+0.5, 1)
				if seen == 1 {
					continue
				}
				seen = max(seen, 0)
				at := image.Pt(x, y)
				if right {
					at.X = size.X - 1 - x
				}
				if bottom {
					at.Y = size.Y - 1 - y
				}
				pix := dst.Pix[dst.PixOffset(at.X, at.Y):][:4]
				light := math.Pow(seen, 1/2.2) // as Gio blends light, not numbers
				for i := range 3 {
					pix[i] = uint8(float64(pix[i]) * light)
				}
				pix[3] = uint8(float64(pix[3]) * seen)
			}
		}
	}
	corner(shape.NW, false, false)
	corner(shape.NE, true, false)
	corner(shape.SW, false, true)
	corner(shape.SE, true, true)
	return dst
}

func (c *pictures) bad(name string) bool {
	p := c.items[name]
	return p != nil && p.bad
}

// trim drops the oldest pictures that are no longer on screen.
func (c *pictures) trim() {
	for c.bytes > c.budget {
		oldest := ""
		for name, p := range c.items {
			if p.ready && p.used < c.frame-1 && (oldest == "" || p.used < c.items[oldest].used) {
				oldest = name
			}
		}
		if oldest == "" {
			return
		}
		c.bytes -= c.items[oldest].bytes
		delete(c.items, oldest)
	}
}

// largePicture is the size in bytes from which a picture is worth forgetting
// soon. Smaller ones make the way back to a page look instant.
const largePicture = 1 << 20

// forget drops the large pictures that are not on screen, or with all also the
// small ones. Those that could not be loaded get another chance, with all even
// the ones on screen.
func (c *pictures) forget(all bool) {
	for name, p := range c.items {
		hidden := p.used < c.frame-1
		if p.ready && hidden && (all || p.bytes >= largePicture) || p.bad && (all || hidden) {
			c.bytes -= p.bytes
			delete(c.items, name)
		}
	}
}

// remote returns a picture from the web, cropped to fill size.
func (a *App) remote(url string, size image.Point) *picture {
	if url == "" {
		return nil
	}
	return a.web.get(url, false, func() (image.Image, error) { return download(url, size) })
}

const (
	maxPictureBytes = 3 << 20
	maxPictureSide  = 2600
)

func download(url string, size image.Point) (image.Image, error) {
	data, err := web.Get(context.Background(), url, maxPictureBytes)
	if err != nil {
		return nil, err
	}
	// Check the size first: a small file can claim to be an enormous picture.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxPictureSide || cfg.Height > maxPictureSide {
		return nil, errors.New(lang.T("the picture has an unreasonable size"))
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return shrink(src, size, true), nil
}

// shrink scales a picture to size. With crop it fills the size exactly,
// otherwise it keeps the whole picture and never enlarges it.
func shrink(src image.Image, size image.Point, crop bool) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	wide := w*size.Y > h*size.X
	if crop {
		if wide {
			w = max(h*size.X/size.Y, 1)
		} else {
			h = max(w*size.Y/size.X, 1)
		}
	} else if w > size.X || h > size.Y {
		if wide {
			size.Y = max(h*size.X/w, 1)
		} else {
			size.X = max(w*size.Y/h, 1)
		}
	} else {
		size = b.Size()
	}
	// Without transparency both formats hold the same bytes. Screenshots of the
	// game come in this one.
	if p, ok := src.(*image.NRGBA); ok && p.Opaque() {
		src = &image.RGBA{Pix: p.Pix, Stride: p.Stride, Rect: p.Rect}
	}
	// Averaging most of a large picture first is many times faster.
	if p, ok := src.(*image.RGBA); ok && w >= 4*size.X && h >= 4*size.Y {
		return shrink(halve(p), size, crop)
	}
	from := image.Rect(0, 0, w, h).Add(b.Min).Add(image.Pt((b.Dx()-w)/2, (b.Dy()-h)/2))
	dst := image.NewRGBA(image.Rectangle{Max: size})
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, from, draw.Src, nil)
	return dst
}

// halve makes one pixel of every four.
func halve(src *image.RGBA) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()/2, b.Dy()/2))
	for y := range b.Dy() / 2 {
		one, two := src.Pix[2*y*src.Stride:], src.Pix[(2*y+1)*src.Stride:]
		out := dst.Pix[y*dst.Stride:][:dst.Stride]
		for i := range out {
			j := i/4*8 + i%4
			out[i] = uint8((int(one[j]) + int(one[j+4]) + int(two[j]) + int(two[j+4]) + 2) / 4)
		}
	}
	return dst
}

// The widths at which pictures are kept, for the places they are shown in.
const (
	tileSide  = 384
	panelSide = 800
	fullSide  = 1600
)

// own returns one of the user's pictures, and whether it cannot be shown. A GIF
// gives its first frame.
func (a *App) own(file string, side int) (p *picture, bad bool) {
	name := fmt.Sprint("own ", side, " ", file)
	p = a.local.get(name, side > tileSide, func() (image.Image, error) {
		data, err := os.ReadFile(filepath.Join(a.dir.Pictures(), file))
		if err != nil {
			return nil, err
		}
		if _, err := checkPicture(data); err != nil {
			return nil, err
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return shrink(img, image.Pt(side, side*3/4), false), nil
	})
	return p, a.local.bad(name)
}

// ownPicture fills a rectangle with one of the user's pictures. It is plain
// while that is loading, and has a symbol if the picture cannot be shown.
func (a *App) ownPicture(gtx layout.Context, file string, size image.Point) {
	fill(gtx, hollow, image.Rectangle{Max: size})
	p, bad := a.own(file, tileSide)
	switch {
	case bad:
		side := gtx.Dp(20)
		defer op.Offset(size.Sub(image.Pt(side, side)).Div(2)).Push(gtx.Ops).Pop()
		iconPicture.layout(20, mist)(gtx)
	case p != nil:
		p.draw(gtx, clip.RRect{Rect: image.Rectangle{Max: size}}, 0.5)
	}
}

const maxOwnBytes = 32 << 20

// checkPicture reports what is wrong with a picture before it is unpacked, and
// returns the file extension it should have.
func checkPicture(data []byte) (string, error) {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", errors.New(lang.T("this is not a PNG, JPEG, WebP or GIF picture"))
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 {
		return "", errors.New(lang.T("the picture has more than 8192 pixels on a side"))
	}
	if kind == "gif" {
		return ".gif", checkGIF(data, cfg.Width, cfg.Height)
	}
	return "." + kind, nil
}

// pickPicture lets the user choose a picture and copies it to the pictures
// folder, so that it stays when the original is moved.
func (a *App) pickPicture(done func(file string)) {
	if a.pick == nil || a.picking {
		return
	}
	a.picking = true
	a.async(func() func() {
		file, err := func() (string, error) {
			f, err := a.pick(".png", ".jpg", ".jpeg", ".webp", ".gif")
			if err != nil {
				return "", err
			}
			defer f.Close()
			data, err := io.ReadAll(io.LimitReader(f, maxOwnBytes+1))
			if err != nil {
				return "", err
			}
			if len(data) > maxOwnBytes {
				return "", errors.New(lang.T("the file is larger than 32 MB"))
			}
			ext, err := checkPicture(data)
			if err != nil {
				return "", err
			}
			return core.Keep(a.dir.Pictures(), ext, data)
		}()
		return func() {
			a.picking = false
			switch {
			case err == nil:
				done(file)
			case !errors.Is(err, explorer.ErrUserDecline):
				a.fail(lang.T("The picture was not added: %s.", err.Error()))
			}
		}
	})
}

// world names the block world that pictures an instance.
type world struct {
	scene string
	seed  uint32
}

// worldOf returns an instance's world. One made without a choice gets a world
// based on its ID, so it never changes.
func worldOf(in core.Instance) world {
	if in.Scene != "" {
		return world{in.Scene, in.Seed}
	}
	h := fnv.New32a()
	h.Write([]byte(in.ID))
	n := h.Sum32()
	return world{scene.All[n%uint32(len(scene.All))].ID, n}
}

// view returns the large picture of a world, or its small one until the large
// one is ready. When keep is set the pictures are also stored on disk, since
// painting a large one takes a second or two.
func (a *App) view(w world, keep bool) *picture {
	quick := a.thumb(w, keep)
	if p := a.paint(w, a.viewSize, 3, keep); p != nil {
		return p
	}
	return quick
}

func (a *App) thumb(w world, keep bool) *picture {
	return a.paint(w, image.Pt(320, 180), 3, keep)
}

func (a *App) paint(w world, size image.Point, samples int, keep bool) *picture {
	name := fmt.Sprintf("%s-%08x-%d-v%d.jpg", scene.Get(w.scene).ID, w.seed, size.X, scene.Version)
	return a.worlds.get(name, true, func() (image.Image, error) {
		draw := func() (image.Image, error) {
			img := scene.Render(scene.Get(w.scene), uint64(w.seed), size.X, size.Y, samples)
			if size == a.viewSize {
				debug.FreeOSMemory() // painting needs far more memory than the result
			}
			return img, nil
		}
		if !keep {
			return draw()
		}
		return kept(filepath.Join(a.dir.Cache(), "worlds", name), draw)
	})
}

// kept returns the picture stored at path, or else makes it and stores it there.
func kept(path string, draw func() (image.Image, error)) (image.Image, error) {
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		if img, err := jpeg.Decode(f); err == nil {
			return img, nil
		}
	}
	img, err := draw()
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}) == nil {
		// Only a cache: if this fails it is made again next time.
		_ = core.WriteFile(path, buf.Bytes())
	}
	return img, nil
}
