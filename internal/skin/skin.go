// Package skin reads Minecraft player skins and draws the player wearing one.
package skin

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// Skin is a decoded skin in the current 64 by 64 layout.
type Skin struct {
	// Slim skins have arms three pixels wide instead of four.
	Slim bool
	// Cape is worn on the back, unless it is nil.
	Cape *Cape
	// Elytra shows the wings that belong to the cape in its place.
	Elytra bool
	tex    *image.NRGBA
}

// Decode reads a skin file and checks that the game would accept it.
func Decode(data []byte) (*Skin, error) {
	// The size is checked before anything is unpacked.
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New(lang.T("this is not a PNG picture"))
	}
	if cfg.Width != 64 || cfg.Height != 64 && cfg.Height != 32 {
		return nil, errors.New(lang.T("a skin must be 64 by 64 pixels, or 64 by 32 for the old kind"))
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	tex := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(tex, tex.Bounds(), src, src.Bounds().Min, draw.Src)
	if cfg.Height == 32 { // the old kind uses mirrored right limbs on the left
		mirrorLimb(tex, image.Pt(0, 16), image.Pt(16, 48))
		mirrorLimb(tex, image.Pt(40, 16), image.Pt(32, 48))
		// Many old skins fill the unused hat with a solid colour. Like the game,
		// take a hat without a single hole as no hat.
		hat := image.Rect(32, 0, 64, 16)
		if solid(tex, hat) {
			draw.Draw(tex, hat, image.Transparent, image.Point{}, draw.Src)
		}
		return &Skin{tex: tex}, nil
	}
	return &Skin{tex: tex, Slim: tex.NRGBAAt(54, 20).A == 0}, nil
}

// Cape is a decoded cape.
type Cape struct{ tex *image.NRGBA }

// DecodeCape reads a cape file. Some are drawn with more pixels than usual.
func DecodeCape(data []byte) (*Cape, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New(lang.T("this is not a PNG picture"))
	}
	if cfg.Width != 2*cfg.Height || cfg.Width%64 != 0 || cfg.Width > 1024 {
		return nil, errors.New(lang.T("a cape must be 64 by 32 pixels"))
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	tex := image.NewNRGBA(image.Rectangle{Max: src.Bounds().Size()})
	draw.Draw(tex, tex.Bounds(), src, src.Bounds().Min, draw.Src)
	return &Cape{tex}, nil
}

// wing is where the elytra begins in the file of a cape.
var wing = image.Pt(22, 0)

// HasElytra reports whether the cape comes with a picture for the elytra.
// Files that somebody has drawn often lack it.
func (c *Cape) HasElytra() bool {
	k := c.tex.Rect.Dx() / 64
	for y := range 22 * k {
		for x := wing.X * k; x < (wing.X+24)*k; x++ {
			if c.tex.NRGBAAt(x, y).A >= 128 {
				return true
			}
		}
	}
	return false
}

// SamePicture reports whether two capes look alike, however their files are
// written.
func (c *Cape) SamePicture(d *Cape) bool { return same(c.tex, d.tex) }

// SamePicture reports whether two skins have the same pixels. The body is not
// compared.
func (s *Skin) SamePicture(t *Skin) bool { return same(s.tex, t.tex) }

// same compares two pictures. The colour of what cannot be seen does not count.
func same(a, b *image.NRGBA) bool {
	if a.Rect != b.Rect {
		return false
	}
	for i := 0; i < len(a.Pix); i += 4 {
		if a.Pix[i+3] != b.Pix[i+3] || a.Pix[i+3] != 0 && !bytes.Equal(a.Pix[i:i+3], b.Pix[i:i+3]) {
			return false
		}
	}
	return true
}

// Head is the face of the player with the hat over it, eight pixels wide.
func (s *Skin) Head() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(img, img.Rect, s.tex, image.Pt(8, 8), draw.Src)
	draw.Draw(img, img.Rect, s.tex, image.Pt(40, 8), draw.Over)
	return img
}

// Picture shows the side of the cape that others see, with every pixel
// enlarged n times.
func (c *Cape) Picture(n int) *image.NRGBA {
	k := c.tex.Rect.Dx() / 64
	img := image.NewNRGBA(image.Rect(0, 0, 10*k*n, 16*k*n))
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			img.SetNRGBA(x, y, c.tex.NRGBAAt(k+x/n, k+y/n))
		}
	}
	return img
}

// Blank is a plain grey player, to show capes on.
func Blank() *Skin {
	tex := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	paint := func(r image.Rectangle, v uint8) {
		draw.Draw(tex, r, image.NewUniform(color.NRGBA{v, v, v + 8, 255}), image.Point{}, draw.Src)
	}
	paint(image.Rect(0, 0, 32, 16), 176)
	paint(image.Rect(16, 16, 40, 32), 120)
	paint(image.Rect(40, 16, 56, 32), 150)
	paint(image.Rect(32, 48, 48, 64), 150)
	paint(image.Rect(0, 16, 16, 32), 92)
	paint(image.Rect(16, 48, 32, 64), 92)
	return &Skin{tex: tex}
}

func solid(tex *image.NRGBA, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if tex.NRGBAAt(x, y).A < 128 {
				return false
			}
		}
	}
	return true
}

func mirrorLimb(tex *image.NRGBA, from, to image.Point) {
	flip := func(sx, dx, y, w, h int) {
		for j := range h {
			for i := range w {
				tex.SetNRGBA(to.X+dx+i, to.Y+y+j, tex.NRGBAAt(from.X+sx+w-1-i, from.Y+y+j))
			}
		}
	}
	flip(4, 4, 0, 4, 4)    // top
	flip(8, 8, 0, 4, 4)    // bottom
	flip(8, 0, 4, 4, 12)   // the inner side becomes the outer one
	flip(0, 8, 4, 4, 12)   // and the other way round
	flip(4, 4, 4, 4, 12)   // front
	flip(12, 12, 4, 4, 12) // back
}

type vec [3]float64

// part is a box of the body. Its texture starts at uv and is laid out for a
// box of the given size, however much the box itself is grown.
type part struct {
	min, max vec
	size     [3]int
	uv       image.Point
	outer    bool // the second layer, which may have holes
	cape     bool // faces backwards and has a texture of its own
	wing     int8 // not 0 for the two wings of an elytra, see furled
}

// furled turns a direction from the axes of the body to those of a wing, as
// it hangs down the back of somebody who stands. The one on the right, with -1,
// mirrors the one on the left.
func furled(v vec, side int8) vec {
	const s, c = 0.25881904510252074, 0.9659258262890683 // 15 degrees
	x := v[0] * float64(side)
	x, y := x*c+v[1]*s, -x*s+v[1]*c
	return vec{x, y*c + v[2]*s, -y*s + v[2]*c}
}

func (s *Skin) parts() []part {
	arm := 4
	if s.Slim {
		arm = 3
	}
	var out []part
	add := func(x, y, z float64, w, h, d int, grow float64, uv, outer image.Point) {
		min, max := vec{x, y, z}, vec{x + float64(w), y + float64(h), z + float64(d)}
		out = append(out, part{min: min, max: max, size: [3]int{w, h, d}, uv: uv})
		for i := range 3 {
			min[i], max[i] = min[i]-grow, max[i]+grow
		}
		out = append(out, part{min: min, max: max, size: [3]int{w, h, d}, uv: outer, outer: true})
	}
	// Feet at y 0, facing +z. The character's right is at negative x.
	add(-4, 24, -4, 8, 8, 8, 0.5, image.Pt(0, 0), image.Pt(32, 0))
	add(-4, 12, -2, 8, 12, 4, 0.25, image.Pt(16, 16), image.Pt(16, 32))
	add(-4-float64(arm), 12, -2, arm, 12, 4, 0.25, image.Pt(40, 16), image.Pt(40, 32))
	add(4, 12, -2, arm, 12, 4, 0.25, image.Pt(32, 48), image.Pt(48, 48))
	add(-4, 0, -2, 4, 12, 4, 0.25, image.Pt(0, 16), image.Pt(0, 32))
	add(0, 0, -2, 4, 12, 4, 0.25, image.Pt(16, 48), image.Pt(0, 48))
	switch {
	case s.Cape != nil && s.Elytra:
		// From where the wing is fixed, and grown by one on all sides.
		left := part{min: vec{-11, -21, -3}, max: vec{1, 1, 1}, size: [3]int{10, 20, 2}, uv: wing, outer: true, wing: 1}
		right := left
		right.wing = -1
		out = append(out, left, right)
	case s.Cape != nil:
		out = append(out, part{min: vec{-5, 8, -3.6}, max: vec{5, 24, -2.6}, size: [3]int{10, 16, 1}, outer: true, cape: true})
	}
	return out
}

// texel returns the colour where a ray meets a face. Axis is the face's
// normal and positive its direction.
func (s *Skin) texel(p *part, hit vec, axis int, positive bool) color.NRGBA {
	at := func(i int, flip bool) int { // position along an axis in texture pixels
		f := (hit[i] - p.min[i]) / (p.max[i] - p.min[i])
		if flip != (p.cape && i != 1) {
			f = 1 - f
		}
		return min(max(int(f*float64(p.size[i])), 0), p.size[i]-1)
	}
	if p.cape && axis != 1 {
		positive = !positive
	}
	w, d := p.size[0], p.size[2]
	var u, v int
	switch {
	case axis == 0 && !positive:
		u, v = at(2, false), d+at(1, true)
	case axis == 0:
		u, v = d+w+at(2, true), d+at(1, true)
	case axis == 1 && positive:
		u, v = d+at(0, false), at(2, false)
	case axis == 1:
		u, v = d+w+at(0, false), at(2, false)
	case positive:
		u, v = d+at(0, false), d+at(1, true)
	default:
		u, v = 2*d+w+at(0, true), d+at(1, true)
	}
	if p.cape || p.wing != 0 {
		k := s.Cape.tex.Rect.Dx() / 64
		return s.Cape.tex.NRGBAAt((p.uv.X+u)*k+k/2, (p.uv.Y+v)*k+k/2)
	}
	return s.tex.NRGBAAt(p.uv.X+u, p.uv.Y+v)
}

// Render draws the player turned by yaw radians, on a transparent background.
// Smooth takes four times as long and softens the edges.
func (s *Skin) Render(yaw float64, w, h int, smooth bool) *image.RGBA {
	const pitch = 0.16 // seen from slightly above
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	parts := s.parts()
	sy, cy := math.Sincos(yaw)
	sp, cp := math.Sincos(pitch)
	// From the camera's axes to the body's.
	turn := func(v vec) vec {
		y, z := v[1]*cp+v[2]*sp, -v[1]*sp+v[2]*cp
		return vec{v[0]*cy - z*sy, y, v[0]*sy + z*cy}
	}
	const distance = 90.0
	tall := 38.0
	if s.Cape != nil && s.Elytra { // the wings need room at the sides, however the player turns
		tall = max(tall, 37*float64(h)/float64(w))
	}
	eye := turn(vec{0, 0, distance})
	eye[1] += 16
	scale := tall / float64(h) / distance
	var wingEye [2]vec // of the right wing and the left one
	for i, side := range []int8{-1, 1} {
		wingEye[i] = furled(vec{eye[0] - 5*float64(side), eye[1] - 24, eye[2] + 2}, side)
	}

	trace := func(px, py float64) (color.NRGBA, bool) {
		dir := turn(vec{(px - float64(w)/2) * scale, (float64(h)/2 - py) * scale, -1})
		best, found := math.Inf(1), color.NRGBA{}
		for i := range parts {
			p, eye, dir := &parts[i], eye, dir
			if p.wing != 0 {
				eye, dir = wingEye[(p.wing+1)/2], furled(dir, p.wing)
			}
			near, far := math.Inf(-1), math.Inf(1)
			nearAxis, farAxis := 0, 0
			for a := range 3 {
				t0, t1 := (p.min[a]-eye[a])/dir[a], (p.max[a]-eye[a])/dir[a]
				if t0 > t1 {
					t0, t1 = t1, t0
				}
				if t0 > near {
					near, nearAxis = t0, a
				}
				if t1 < far {
					far, farAxis = t1, a
				}
			}
			if near > far || near >= best {
				continue
			}
			look := func(t float64, axis int, positive bool) bool {
				if t >= best {
					return false
				}
				c := s.texel(p, vec{eye[0] + dir[0]*t, eye[1] + dir[1]*t, eye[2] + dir[2]*t}, axis, positive)
				if p.outer && c.A < 128 {
					return false
				}
				light := [3]float64{0.8, 1, 0.94}[axis]
				if axis == 1 && !positive {
					light = 0.55
				}
				best = t
				found = color.NRGBA{uint8(float64(c.R) * light), uint8(float64(c.G) * light), uint8(float64(c.B) * light), 255}
				return true
			}
			// Through a hole in the outer layer its inside can be seen.
			if !look(near, nearAxis, dir[nearAxis] < 0) && p.outer {
				look(far, farAxis, dir[farAxis] > 0)
			}
		}
		return found, !math.IsInf(best, 1)
	}

	rays, first, step := 1, 0.5, 0.0
	if smooth {
		rays, first, step = 4, 0.25, 0.5
	}
	var next atomic.Int32
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), 8) {
		wg.Go(func() {
			for {
				y := int(next.Add(1)) - 1
				if y >= h {
					return
				}
				for x := range w {
					var r, g, b, n int
					for i := range rays {
						c, ok := trace(float64(x)+first+step*float64(i&1), float64(y)+first+step*float64(i>>1))
						if ok {
							r, g, b, n = r+int(c.R), g+int(c.G), b+int(c.B), n+1
						}
					}
					if n > 0 {
						img.SetRGBA(x, y, color.RGBA{uint8(r / rays), uint8(g / rays), uint8(b / rays), uint8(n * 255 / rays)})
					}
				}
			}
		})
	}
	wg.Wait()
	return img
}
