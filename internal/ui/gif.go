package ui

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/gif"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// maxGIF is how many pixels all frames of a GIF may have together. Unpacked,
// each takes a byte.
const maxGIF = 48 << 20

// checkGIF adds up the frames without unpacking them.
func checkGIF(data []byte, w, h int) error {
	broken := errors.New(lang.T("the GIF is damaged"))
	if w > 1920 || h > 1920 {
		return errors.New(lang.T("the GIF has more than 1920 pixels on a side"))
	}
	if len(data) < 13 {
		return broken
	}
	table := func(flags byte) int { // size of a colour table
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << (flags&7 + 1)
	}
	at, pixels := 13+table(data[10]), 0
	blocks := func() bool { // skips data up to an empty block
		for at < len(data) {
			n := int(data[at])
			at += n + 1
			if n == 0 {
				return true
			}
		}
		return false
	}
	for at < len(data) {
		switch data[at] {
		case 0x21: // extension
			at += 2
		case 0x2c: // frame
			if at+10 >= len(data) {
				return broken
			}
			d := data[at:]
			pixels += (int(d[5]) | int(d[6])<<8) * (int(d[7]) | int(d[8])<<8)
			at += 10 + table(d[9]) + 1
		case 0x3b: // end
			if pixels > maxGIF {
				return errors.New(lang.T("the GIF is too long to play without using a lot of memory. Make it shorter or smaller"))
			}
			return nil
		default:
			return broken
		}
		if !blocks() {
			return broken
		}
	}
	return broken
}

// movie plays a GIF. There is never more than one.
type movie struct {
	file  string
	shown bool // in this frame
	gif   *gif.GIF
	next  int // frame
	due   time.Time

	canvas, before *image.RGBA
	out            [2]*image.RGBA // taking turns, as one may still be on its way to the screen
	img            paint.ImageOp
}

// play returns the current frame of a GIF, or false if it should not move or
// is still loading.
func (a *App) play(gtx layout.Context, file string) (paint.ImageOp, bool) {
	if a.settings.Frozen || a.settings.Calm {
		return paint.ImageOp{}, false
	}
	if a.movie == nil || a.movie.file != file {
		m := &movie{file: file}
		a.movie = m
		a.async(func() func() {
			data, err := os.ReadFile(filepath.Join(a.dir.Pictures(), file))
			if err != nil {
				return nil
			}
			if _, err := checkPicture(data); err != nil {
				return nil
			}
			g, err := gif.DecodeAll(bytes.NewReader(data))
			if err != nil || len(g.Image) < 2 {
				return nil // the first frame is enough
			}
			// Unpacking leaves about as much garbage as the GIF takes itself, and with
			// little else going on it would stay for minutes.
			data = nil
			debug.FreeOSMemory()
			return func() { m.gif = g }
		})
	}
	m := a.movie
	m.shown = true
	if m.gif == nil {
		return paint.ImageOp{}, false
	}
	if m.canvas == nil || !a.away && !gtx.Now.Before(m.due) {
		wait := m.step()
		m.due = gtx.Now.Add(wait)
	}
	if !a.away { // no use of the processor while the user is elsewhere
		gtx.Execute(op.InvalidateCmd{At: m.due})
	}
	return m.img, true
}

// stamp draws a frame over the canvas. The draw package can do it too, but has no
// fast way for palettes and takes many times as long.
func stamp(dst *image.RGBA, src *image.Paletted) {
	var colors [256][4]byte // transparent beyond the palette
	for i, c := range src.Palette {
		r, g, b, a := c.RGBA()
		colors[i] = [4]byte{byte(r >> 8), byte(g >> 8), byte(b >> 8), byte(a >> 8)}
	}
	r := src.Rect.Intersect(dst.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		from := src.Pix[src.PixOffset(r.Min.X, y):][:r.Dx()]
		to := dst.Pix[dst.PixOffset(r.Min.X, y):][:4*r.Dx()]
		for x, i := range from {
			if c := colors[i]; c[3] != 0 { // a GIF has no half transparent pixels
				copy(to[4*x:4*x+4], c[:])
			}
		}
	}
}

// step draws the next frame and returns how long it stays.
func (m *movie) step() time.Duration {
	g := m.gif
	if m.canvas == nil || m.next == len(g.Image) {
		r := image.Rect(0, 0, g.Config.Width, g.Config.Height)
		if m.canvas == nil {
			m.canvas, m.before = image.NewRGBA(r), image.NewRGBA(r)
			m.out = [2]*image.RGBA{image.NewRGBA(r), image.NewRGBA(r)}
		}
		clear(m.canvas.Pix)
		m.next = 0
	} else if last := m.next - 1; last >= 0 && last < len(g.Disposal) {
		switch g.Disposal[last] {
		case gif.DisposalBackground:
			draw.Draw(m.canvas, g.Image[last].Rect, image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			copy(m.canvas.Pix, m.before.Pix)
		}
	}
	i := m.next
	if i < len(g.Disposal) && g.Disposal[i] == gif.DisposalPrevious {
		copy(m.before.Pix, m.canvas.Pix)
	}
	stamp(m.canvas, g.Image[i])
	out := m.out[i&1]
	copy(out.Pix, m.canvas.Pix)
	m.img = paint.NewImageOp(out)
	m.next++
	if g.Delay[i] <= 1 {
		return 100 * time.Millisecond // what browsers do
	}
	return max(time.Duration(g.Delay[i])*10*time.Millisecond, 33*time.Millisecond)
}
