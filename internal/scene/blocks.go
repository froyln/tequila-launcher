package scene

import "math"

type block uint8

const (
	air block = iota
	grass
	dirt
	soil
	stone
	sand
	clayA
	clayB
	clayC
	water
	lava
	snow
	ice
	rock // netherrack-like
	basalt
	pale // floating isle stone
	violet
	log
	planks
	roof
	adobe
	window
	lamp
	crystal
	leaves
	needles
	petals
	fronds
	agave // from here on: drawn from a 16-voxel model
	tuft
	flower
)

// tint gives each block four shades, picked per texel.
var tint = [...][4]vec{
	grass:   {hex(0x6aa83e), hex(0x5d9a36), hex(0x77b548), hex(0x528a30)},
	dirt:    {hex(0x86603f), hex(0x79553a), hex(0x936b48), hex(0x6a4a32)},
	soil:    {hex(0xa8512f), hex(0x9a4829), hex(0xb55c36), hex(0x873d22)},
	stone:   {hex(0x7d7f86), hex(0x73757c), hex(0x888a91), hex(0x676970)},
	sand:    {hex(0xe6d3a0), hex(0xdcc793), hex(0xeedcae), hex(0xd2bb86)},
	clayA:   {hex(0xb5603a), hex(0xab5834), hex(0xbe6841), hex(0xa05030)},
	clayB:   {hex(0xd99a5b), hex(0xcf9052), hex(0xe0a466), hex(0xc58648)},
	clayC:   {hex(0x8a4032), hex(0x80392c), hex(0x94483a), hex(0x743226)},
	water:   {hex(0x1f6f8f), hex(0x1f6f8f), hex(0x1f6f8f), hex(0x1f6f8f)},
	lava:    {hex(0xff8a1f), hex(0xff6a10), hex(0xffb23e), hex(0xf24e08)},
	snow:    {hex(0xf2f7fb), hex(0xe9f1f8), hex(0xf8fbfd), hex(0xdfeaf4)},
	ice:     {hex(0x8fbfe8), hex(0x84b5e0), hex(0x9ccaf0), hex(0x7aabd8)},
	rock:    {hex(0x6e3a40), hex(0x603138), hex(0x7d454a), hex(0x4d252c)},
	basalt:  {hex(0x524d5c), hex(0x484352), hex(0x5e5868), hex(0x3b3644)},
	pale:    {hex(0xdcdba4), hex(0xd1d098), hex(0xe5e4b2), hex(0xc4c28a)},
	violet:  {hex(0x8d5bb8), hex(0x7f4fa9), hex(0x9c69c8), hex(0x71439a)},
	log:     {hex(0x6b4a2c), hex(0x5e4026), hex(0x785434), hex(0x51361f)},
	planks:  {hex(0xb28850), hex(0xa77e48), hex(0xbb925a), hex(0x9a733f)},
	roof:    {hex(0x9c3f2c), hex(0x8f3726), hex(0xa94834), hex(0x7f2f20)},
	adobe:   {hex(0xf0dcb8), hex(0xe8d2ab), hex(0xf5e4c4), hex(0xdec79d)},
	window:  {hex(0xffc862), hex(0xffc862), hex(0xffd888), hex(0xffba48)},
	lamp:    {hex(0xffd27a), hex(0xffc45a), hex(0xffe29c), hex(0xffb743)},
	crystal: {hex(0xd58bff), hex(0xc070f5), hex(0xe8b0ff), hex(0xa655e0)},
	leaves:  {hex(0x3f8a2f), hex(0x357a28), hex(0x4c9a38), hex(0x2b6821)},
	needles: {hex(0x2f6650), hex(0x285845), hex(0x39755d), hex(0x214a3a)},
	petals:  {hex(0xf5a9c8), hex(0xee96ba), hex(0xfbc0d8), hex(0xe283aa)},
	fronds:  {hex(0x5aa53a), hex(0x4c9430), hex(0x6cb646), hex(0x3f8027)},
	agave:   {hex(0x5f9f9a), hex(0x4f8c8a), hex(0x7bb8ae), hex(0x3d7377)},
	tuft:    {hex(0x74b545), hex(0x66a53b), hex(0x84c452), hex(0x589431)},
	flower:  {hex(0x5d9a36), hex(0xf5d14a), hex(0xf2f2f2), hex(0xe86a5a)},
}

func (b block) model() bool  { return b >= agave }
func (b block) cutout() bool { return b >= leaves && b <= fronds }
func (b block) solid() bool  { return b != air && b != water && b != lava && !b.model() }

// glow is how strongly a block gives off its own colour.
func (b block) glow() float64 {
	switch b {
	case lava:
		return 1.5
	case window:
		return 3.2
	case lamp:
		return 4
	case crystal:
		return 1.3
	}
	return 0
}

// texel returns the colour of one of the 16 by 16 pixels on a block face.
// Holes in leaves return false.
func texel(b block, side bool, u, v float64, cx, cy, cz int, dist float64) (vec, bool) {
	tx, ty := int(u*16)&15, int(v*16)&15
	r := hash(cx*16+tx, cy*31+ty, cz*16, 77)
	shades := &tint[b]
	if b.cutout() && r > 0.8 && dist < 90 {
		return vec{}, false
	}
	switch b {
	case grass, snow, violet:
		if side { // ragged edge over the layer below
			edge := 12 - int(hash(cx*16+tx, cy, cz*16, 5)*3)
			if ty < edge {
				under := dirt
				if b == violet {
					under = pale
				}
				shades = &tint[under]
			}
		}
	case log:
		if side {
			r = hash(cx+tx/2, cz, tx/2, 9)
		}
	case planks:
		if ty%4 == 0 {
			return shades[3].scale(0.7), true
		}
		r = hash(ty/4, tx/5, cx+cy*7+cz*13, 9)
	case roof:
		if (ty+tx/8*2)%4 == 0 {
			return shades[3].scale(0.75), true
		}
	case lava: // slow, blotchy swirls instead of single pixels
		wx, wy := cx*16+tx, cz*16+ty
		if side {
			wx, wy = (cx+cz)*16+tx, cy*5+ty/3
		}
		n := fbm(float64(wx/2)/9, float64(wy/2)/9, 41)
		return mix(hex(0xd03804), hex(0xffc850), smooth(0.3, 0.72, n)), true
	case window:
		if tx == 0 || ty == 0 || tx == 15 || ty == 15 || tx == 7 || ty == 7 {
			return hex(0x4a3320).scale(0.3), true
		}
	}
	c := shades[int(r*4)&3]
	if dist > 60 { // distant texture would only shimmer
		avg := shades[0].add(shades[1]).add(shades[2]).add(shades[3]).scale(0.25)
		c = mix(c, avg, smooth(60, 130, dist))
	}
	return c, true
}

// A model is a plant made of 16 by 16 by 16 small voxels. Values are shade
// numbers plus one, and zero is empty.
type model [16][16][16]uint8

var models = func() map[block]*model {
	put := func(m *model, x, y, z float64, shade uint8) {
		i, j, k := int(math.Floor(x)), int(math.Floor(y)), int(math.Floor(z))
		if i >= 0 && j >= 0 && k >= 0 && i < 16 && j < 16 && k < 16 {
			m[i][j][k] = shade
		}
	}
	ag, tu, fl := new(model), new(model), new(model)
	// A rosette of stiff leaves, steeper towards the middle.
	for ring := range 4 {
		n := 11 - 2*ring
		for i := range n {
			a := (float64(i) + 0.5*float64(ring)) / float64(n) * 2 * math.Pi
			rise := 0.35 + 0.42*float64(ring)
			length := 9.5 - 0.3*float64(ring)
			for s := 0.0; s < length; s += 0.4 {
				t := s / length
				r := s * math.Cos(rise)
				y := s*math.Sin(rise)*1.35 + 0.5
				shade := uint8(2 + (i+ring)%2)
				if t > 0.55 {
					shade = 3
				}
				if t < 0.25 {
					shade = 4
				}
				w := 0.9 * (1 - t)
				for _, o := range []float64{-w, 0, w} {
					put(ag, 8+r*math.Cos(a)-o*math.Sin(a), y, 8+r*math.Sin(a)+o*math.Cos(a), shade)
				}
			}
		}
	}
	for i := range 16 {
		x, z := hash(i, 1, 0, 3)*15, hash(i, 2, 0, 3)*15
		h := 4 + int(hash(i, 3, 0, 3)*9)
		for y := range h {
			put(tu, x+float64(y)*0.12, float64(y), z, uint8(1+(i+y/4)%3))
		}
	}
	for i := range 4 {
		x, z := 3+hash(i, 4, 0, 3)*10, 3+hash(i, 5, 0, 3)*10
		h := 5 + int(hash(i, 6, 0, 3)*5)
		for y := range h {
			put(fl, x, float64(y), z, 1)
		}
		c := uint8(2 + i%3)
		for _, d := range [][3]float64{{0, 0, 0}, {1, 0, 0}, {-1, 0, 0}, {0, 0, 1}, {0, 0, -1}, {0, 1, 0}} {
			put(fl, x+d[0], float64(h)+d[1], z+d[2], c)
		}
	}
	return map[block]*model{agave: ag, tuft: tu, flower: fl}
}()
