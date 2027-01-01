// Package scene paints small block worlds. Every instance gets one as its
// picture. They are computed, so the launcher ships no artwork and downloads
// none. The package draws into ordinary images and knows nothing about the UI.
package scene

import "math"

// Version changes whenever scenes start to look different, so that stored
// pictures can be told apart.
const Version = 3

// Scene is a kind of world.
type Scene struct {
	ID   string
	Name string

	zenith, horizon, below vec // sky
	sun, sunColour         vec
	sunSize                float64
	skyLight, bounce       vec // light from above and from below
	fog                    float64
	deep                   vec // water
	clouds, stars, aurora  float64
	exposure               float64
	dye                    map[block]vec // factors for the colour of blocks
	swap                   [3]int        // which channel goes where, all zero for no change

	build func(w *world) camera
}

type camera struct {
	at         vec
	yaw, pitch float64
	fov        float64 // half height of the view at distance 1
}

// Get returns the scene with the given ID, or the first one.
func Get(id string) *Scene {
	for i := range All {
		if All[i].ID == id {
			return &All[i]
		}
	}
	return &All[0]
}

// All lists the scenes in display order.
var All = []Scene{
	{
		ID: "agave", Name: "Agave fields",
		zenith: hex(0x35589f), horizon: hex(0xff9d5c), below: hex(0xc9764a),
		sun: vec{-0.12, 0.27, 0.95}.unit(), sunColour: hex(0xffb868).scale(3.6), sunSize: 0.055,
		skyLight: hex(0xa3a6dc).scale(0.95), bounce: hex(0xc0683e).scale(0.6),
		fog: 270, clouds: 0.5, exposure: 1, build: buildAgave,
	}, {
		ID: "meadow", Name: "River meadow",
		zenith: hex(0x2f78d6), horizon: hex(0xbfe3f7), below: hex(0x8fc0dd),
		sun: vec{-0.55, 0.62, -0.35}.unit(), sunColour: hex(0xfff0cc).scale(2.6), sunSize: 0.05,
		skyLight: hex(0x9cc6f5).scale(0.8), bounce: hex(0x7a9a58).scale(0.3),
		fog: 300, deep: hex(0x12617f), clouds: 0.58, exposure: 0.95,
		build: func(w *world) camera { return buildValley(w, leaves) },
	}, {
		ID: "cherry", Name: "Cherry grove",
		zenith: hex(0x6a8fe0), horizon: hex(0xffd3de), below: hex(0xd9a5c0),
		sun: vec{-0.6, 0.36, 0.2}.unit(), sunColour: hex(0xffd9b0).scale(2.7), sunSize: 0.05,
		skyLight: hex(0xc0b8f0).scale(0.8), bounce: hex(0xc88aa0).scale(0.35),
		fog: 270, deep: hex(0x2a6d9a), clouds: 0.52, exposure: 1,
		build: func(w *world) camera { return buildValley(w, petals) },
	}, {
		ID: "frost", Name: "Frozen night",
		zenith: hex(0x070d26), horizon: hex(0x2c4f7e), below: hex(0x1c3558),
		sun: vec{-0.2, 0.33, 0.85}.unit(), sunColour: hex(0xa9c6ff).scale(0.75), sunSize: 0.03,
		skyLight: hex(0x4d8fb0).scale(0.42), bounce: hex(0x4a6fa8).scale(0.16),
		fog: 260, deep: hex(0x0c2947), stars: 1, aurora: 1, exposure: 1.25, build: buildFrost,
	}, {
		ID: "ember", Name: "Ember caverns",
		zenith: hex(0x1a0a10), horizon: hex(0x5e1d16), below: hex(0x8a3010),
		sun: vec{0.2, 0.9, -0.3}.unit(), sunColour: hex(0xff7040).scale(0.12),
		skyLight: hex(0x9a6a80).scale(0.7), bounce: hex(0xff8a48).scale(0.7),
		fog: 150, exposure: 1.1, build: buildEmber,
	}, {
		ID: "islands", Name: "Coral islands",
		zenith: hex(0x1277d4), horizon: hex(0xa8ecf0), below: hex(0x5cc4d0),
		sun: vec{0.5, 0.7, -0.3}.unit(), sunColour: hex(0xfff2d0).scale(2.7), sunSize: 0.05,
		skyLight: hex(0x96d4f5).scale(0.85), bounce: hex(0x70c0b0).scale(0.4),
		fog: 230, deep: hex(0x0c8c9c), clouds: 0.56, exposure: 0.95, build: buildIslands,
	}, {
		ID: "isles", Name: "Sky isles",
		zenith: hex(0x0c0a2c), horizon: hex(0x9a5aa8), below: hex(0x2a1850),
		sun: vec{-0.62, 0.36, 0.5}.unit(), sunColour: hex(0xffd0d8).scale(2.1), sunSize: 0.09,
		skyLight: hex(0x8a6ad8).scale(0.75), bounce: hex(0xb050a8).scale(0.5),
		fog: 300, stars: 0.9, exposure: 1.05, build: buildIsles,
	},
}

// eye places the camera above the ground at x, z.
func eye(w *world, x, z int, up, yaw, pitch, fov float64) camera {
	return camera{at: vec{float64(x) + 0.5, float64(w.ground(x, z)) + up, float64(z) + 0.5}, yaw: yaw, pitch: pitch, fov: fov}
}

func buildAgave(w *world) camera {
	s := w.seed
	height := func(x, z float64) float64 {
		h := 12 + math.Floor(fbm(x/46, z/46, s)*7)
		far := smooth(105, 150, z) * smooth(8, 40, math.Abs(x-midX+z*0.13)) // open towards the sun
		if m := noise(x/27+3, z/30, s+40); far > 0.3 && m > 0.5 {           // flat-topped hills
			h += math.Floor(smooth(0.5, 0.58, m)*4)*(3+far*5) + math.Floor(smooth(0.68, 0.74, m)*12)
		}
		return h
	}
	w.terrain(height, soil, soil, clayA)
	bands := []block{clayA, clayA, clayB, clayA, clayC, clayC, clayA, clayB, clayB, clayA, clayC}
	for z := range sizeZ {
		for x := range sizeX {
			for y := 20; y < w.ground(x, z); y++ {
				w.set(x, y, z, bands[y%len(bands)])
			}
		}
	}
	w.hacienda(midX+20, 46)
	w.scatter(0.62, func(x, z int) float64 {
		if z < 110 && x%3 == 0 {
			return 0.62
		}
		return 0
	}, func(x, z int) {
		if y := w.ground(x, z); y < 21 && w.at(x, y-1, z) == soil {
			w.set(x, y, z, agave)
		}
	})
	w.scatter(0.0009, func(x, z int) float64 { return 0.0009 }, func(x, z int) {
		if z > 28 && w.ground(x, z) < 21 && (x < midX || x > midX+44) {
			w.tree(x, z, leaves)
		}
	})
	return eye(w, midX, 3, 4.4, 0.1, -0.05, 0.56)
}

func buildValley(w *world, foliage block) camera {
	s := w.seed
	river := func(z float64) float64 { return midX + 6 + 17*math.Sin(z/27+2.2) + z*0.1 }
	height := func(x, z float64) float64 {
		d := math.Abs(x - river(z))
		h := 9 + smooth(4, 13, d)*5
		if d > 12 { // noise is slow, so only where it shows
			h += smooth(12, 70, d) * 17 * fbm(x/42, z/42, s)
		}
		if z > 105 {
			h += smooth(105, 190, z) * 52 * math.Pow(fbm(x/52, z/60, s+9), 1.35)
		}
		return h
	}
	w.terrain(height, grass, dirt, stone)
	for z := range sizeZ {
		for x := range sizeX {
			y := w.ground(x, z)
			switch {
			case y > 46+int(hash(x, 1, z, s)*5):
				w.set(x, y-1, z, snow)
				w.set(x, y-2, z, snow)
			case y > 37:
				w.box(x, y-3, z, x, y-1, z, stone)
			case y <= 13:
				w.box(x, max(y-3, 0), z, x, y-1, z, sand)
			}
		}
	}
	w.flood(11, water)
	hx := int(river(52)) + 22
	if foliage == petals {
		w.pagoda(hx+2, 50)
		w.gate(int(river(33)), 33, 11)
	} else {
		w.windmill(hx+3, 56)
	}
	density := 0.009
	if foliage == petals {
		density = 0.014
	}
	w.scatter(density*1.9, func(x, z int) float64 {
		open := math.Abs(float64(x-midX)-float64(z)*0.13) < 15+float64(z)*0.38
		if z < 70 && open || z > 170 || math.Abs(float64(x-hx)) < 14 && z < 66 {
			return 0
		}
		return density * (0.3 + 1.6*fbm(float64(x)/30, float64(z)/30, s+3))
	}, func(x, z int) {
		if y := w.ground(x, z); w.at(x, y-1, z) == grass && w.at(x, y, z) == air {
			w.tree(x, z, foliage)
		}
	})
	w.scatter(0.2, func(x, z int) float64 { return 0.2 }, func(x, z int) {
		if y := w.ground(x, z); z < 100 && w.at(x, y-1, z) == grass && w.at(x, y, z) == air {
			b := tuft
			if hash(x, 5, z, s) < 0.22 {
				b = flower
			}
			w.set(x, y, z, b)
		}
	})
	return eye(w, midX-9, 3, 6.5, 0.13, -0.06, 0.56)
}

func buildFrost(w *world) camera {
	s := w.seed
	height := func(x, z float64) float64 {
		lake := math.Hypot((x-midX-4)/34, (z-44)/26)
		h := 11 + smooth(0.8, 1.6, lake)*6 + smooth(1.2, 3, lake)*14*fbm(x/36, z/36, s)
		if z > 95 {
			h += smooth(95, 180, z) * 62 * math.Pow(fbm(x/44, z/52, s+9), 1.3)
		}
		return h
	}
	w.terrain(height, snow, dirt, stone)
	for z := range sizeZ {
		for x := range sizeX {
			if w.ground(x, z) <= 12 {
				w.set(x, 12, z, ice)
			}
			if y := w.ground(x, z); y > 34 && hash(x/2, y/3, z/2, s) < 0.35 {
				w.set(x, y-1, z, stone)
			}
		}
	}
	w.house(midX+31, 62, planks, snow)
	for i := range 5 { // lanterns along the shore
		x, z := midX+24-i*4, 60-i*2
		y := w.ground(x, z)
		w.box(x, y, z, x, y+1, z, log)
		w.lamp(x, y+2, z, lamp, warm, 9)
	}
	w.scatter(0.03, func(x, z int) float64 {
		if z < 40 && math.Abs(float64(x-midX)) < 10+float64(z)*0.5 || z > 160 || x > midX+20 && x < midX+43 && z < 80 {
			return 0
		}
		return 0.03 * fbm(float64(x)/24, float64(z)/24, s+3)
	}, func(x, z int) {
		if y := w.ground(x, z); w.at(x, y-1, z) == snow {
			w.tree(x, z, needles)
		}
	})
	return eye(w, midX-2, 4, 6, 0.12, 0.03, 0.56)
}

func buildEmber(w *world) camera {
	s := w.seed
	path := func(z float64) float64 { return midX + 8 + 20*math.Sin(z/30+1) }
	w.terrain(func(x, z float64) float64 {
		d := math.Abs(x - path(z))
		return 5 + smooth(9, 26, d)*(9+fbm(x/18, z/18, s)*22) + smooth(60, 120, math.Abs(x-midX))*25
	}, rock, rock, basalt)
	for z := range sizeZ { // ceiling with hanging rock
		for x := range sizeX {
			n := fbm(float64(x)/15, float64(z)/15, s+5)
			low := 66 - int(math.Pow(n, 2.2)*52)
			w.box(x, low, z, x, sizeY-1, z, rock)
			if hash(x/3, 4, z/3, s) < 0.012 && low < 60 {
				w.lamp(x, low-1, z, lamp, hex(0xffb050).scale(0.5), 12)
			}
		}
	}
	w.flood(9, lava)
	w.fortress(midX+30, 66, 9)
	for i := range 7 { // lava falls
		z := 48 + i*22
		side := float64(1 - 2*(i%2))
		x := int(path(float64(z)) + side*(15+hash(i, 0, 0, s)*12))
		w.box(x, 9, z, x+1+i%3, 70, z+1, lava)
		w.lights = append(w.lights, light{vec{float64(x), 22, float64(z) - 3}, hex(0xff7a28).scale(4), 26})
	}
	for z := 20; z < 160; z += 14 {
		w.lights = append(w.lights, light{vec{path(float64(z)), 12, float64(z)}, hex(0xff8030).scale(3), 24})
	}
	return camera{at: vec{path(4) - 2, 25, 4}, yaw: 0.02, pitch: -0.12, fov: 0.6}
}

func buildIslands(w *world) camera {
	s := w.seed
	type isle struct{ x, z, r, h float64 }
	isles := []isle{{midX + 27, 56, 26, 13}, {midX - 40, 88, 24, 12}, {midX - 8, 6, 13, 6}, {midX + 88, 120, 36, 24}, {midX - 100, 150, 44, 32}, {midX + 8, 175, 40, 26}}
	w.terrain(func(x, z float64) float64 {
		h := 4 + fbm(x/20, z/20, s)*5
		ragged := (fbm(x/13, z/13, s+2) - 0.5) * 0.7
		for _, i := range isles {
			d := math.Hypot(x-i.x, z-i.z)/i.r + ragged
			h += i.h * smooth(1.15, 0.1, d)
		}
		return h
	}, grass, dirt, stone)
	for z := range sizeZ {
		for x := range sizeX {
			if y := w.ground(x, z); y <= 14 {
				w.box(x, max(y-4, 0), z, x, y-1, z, sand)
			}
		}
	}
	w.flood(10, water)
	w.pier(midX+14, 26, 44, 12)
	w.house(midX+25, 50, planks, fronds)
	w.scatter(0.016, func(x, z int) float64 { return 0.016 }, func(x, z int) {
		y := w.ground(x, z)
		if near := x > midX+2 && x < midX+40 && z < 64; y > 11 && z > 14 && !near && w.at(x, y, z) == air {
			w.tree(x, z, fronds)
		}
	})
	w.scatter(0.25, func(x, z int) float64 { return 0.25 }, func(x, z int) {
		if y := w.ground(x, z); w.at(x, y-1, z) == grass && w.at(x, y, z) == air {
			w.set(x, y, z, tuft)
		}
	})
	return camera{at: vec{midX - 6, 19, 3}, yaw: 0.1, pitch: -0.08, fov: 0.56}
}

func buildIsles(w *world) camera {
	s := w.seed
	isle := func(cx, cy, cz int, r float64) {
		for dx := -int(r) - 3; dx <= int(r)+3; dx++ {
			for dz := -int(r) - 3; dz <= int(r)+3; dz++ {
				x, z := cx+dx, cz+dz
				d := math.Hypot(float64(dx), float64(dz))/r + (fbm(float64(x)/9, float64(z)/9, s)-0.5)*0.5
				if d >= 1 {
					continue
				}
				top := cy + int((1-d)*3*fbm(float64(x)/7, float64(z)/7, s+1)*2)
				depth := math.Pow(1-d, 0.8)*r*0.9 + hash(x, 3, z, s)*2.5
				for y := top - int(depth); y <= top; y++ {
					b := pale
					if y == top {
						b = violet
					}
					w.set(x, y, z, b)
				}
			}
		}
	}
	isle(midX-4, 28, 7, 13)
	isle(midX+27, 29, 54, 21)
	for i := range 16 {
		z := 62 + i*10
		x := midX + int((hash(i, 1, 0, s)-0.5)*float64(z)*1.7)
		r := 7 + hash(i, 3, 0, s)*17
		if clear := 1.3*r + 8; math.Abs(float64(x-midX-25)) < clear && math.Abs(float64(z-57)) < clear {
			continue // would lift the spire off its island
		}
		isle(x, 24+int(hash(i, 2, 0, s)*36), z, r)
	}
	w.spire(midX+25, 52)
	w.scatter(0.011, func(x, z int) float64 { return 0.011 }, func(x, z int) {
		y := w.ground(x, z)
		if y < 5 || z < 30 || w.at(x, y-1, z) != violet || x > midX+17 && x < midX+35 && z > 40 && z < 64 {
			return
		}
		if hash(x, 6, z, s) < 0.55 {
			w.tree(x, z, petals)
			return
		}
		for i := range 4 + int(hash(x, 8, z, s)*5) {
			w.set(x, y+i, z, crystal)
		}
		w.lights = append(w.lights, light{vec{float64(x) + 0.5, float64(y) + 2, float64(z) - 1.5}, hex(0xb060ff).scale(2), 10})
	})
	return camera{at: vec{midX - 5, 41, 2}, yaw: 0.1, pitch: -0.07, fov: 0.58}
}
