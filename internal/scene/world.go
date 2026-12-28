package scene

import (
	"math"
	"sync"
)

const (
	sizeX = 320
	sizeY = 96
	sizeZ = 232
	midX  = sizeX / 2
)

type light struct {
	at     vec
	colour vec
	reach  float64
}

// world is the block grid that a scene is drawn from.
type world struct {
	cells  []block
	top    int // everything from this height on is air
	lights []light
	seed   uint64
}

func newWorld(seed uint64) *world {
	if cells, ok := spare.Get().(*[]block); ok {
		clear(*cells)
		return &world{cells: *cells, seed: seed}
	}
	return &world{cells: make([]block, sizeX*sizeY*sizeZ), seed: seed}
}

// spare keeps the memory of finished worlds for the next one.
var spare sync.Pool

func (w *world) free() { spare.Put(&w.cells) }

// measure finds the top, once all blocks are in place.
func (w *world) measure() {
	w.top = 1
	for i := 0; i < len(w.cells); i += sizeY {
		for w.top < sizeY && !empty(w.cells[i+w.top:i+sizeY]) {
			w.top++
		}
	}
}

func empty(cells []block) bool {
	for _, b := range cells {
		if b != air {
			return false
		}
	}
	return true
}

func inside(x, y, z int) bool {
	return uint(x) < sizeX && uint(y) < sizeY && uint(z) < sizeZ
}

func (w *world) at(x, y, z int) block {
	if !inside(x, y, z) {
		return air
	}
	return w.cells[(z*sizeX+x)*sizeY+y]
}

func (w *world) set(x, y, z int, b block) {
	if inside(x, y, z) {
		w.cells[(z*sizeX+x)*sizeY+y] = b
	}
}

// ground returns the height of the first free space above the terrain.
func (w *world) ground(x, z int) int {
	for y := sizeY - 1; y >= 0; y-- {
		if w.at(x, y, z).solid() {
			return y + 1
		}
	}
	return 0
}

func (w *world) box(x0, y0, z0, x1, y1, z1 int, b block) {
	for z := z0; z <= z1; z++ {
		for x := x0; x <= x1; x++ {
			for y := y0; y <= y1; y++ {
				w.set(x, y, z, b)
			}
		}
	}
}

// terrain fills columns using height, with top over under over deep.
func (w *world) terrain(height func(x, z float64) float64, top, under, deep block) {
	for z := range sizeZ {
		for x := range sizeX {
			h := min(int(height(float64(x), float64(z))), sizeY-12)
			for y := range h + 1 {
				b := deep
				switch {
				case y == h:
					b = top
				case y > h-4:
					b = under
				}
				w.set(x, y, z, b)
			}
		}
	}
}

func (w *world) flood(level int, b block) {
	for z := range sizeZ {
		for x := range sizeX {
			for y := level; y >= 0 && w.at(x, y, z) == air; y-- {
				w.set(x, y, z, b)
			}
		}
	}
}

func (w *world) lamp(x, y, z int, b block, colour vec, reach float64) {
	w.set(x, y, z, b)
	w.lights = append(w.lights, light{vec{float64(x) + 0.5, float64(y) + 0.5, float64(z) + 0.5}, colour, reach})
}

func (w *world) blob(x, y, z int, rx, ry float64, b block) {
	for dx := -int(rx) - 1; dx <= int(rx)+1; dx++ {
		for dz := -int(rx) - 1; dz <= int(rx)+1; dz++ {
			for dy := -int(ry) - 1; dy <= int(ry)+1; dy++ {
				d := float64(dx*dx+dz*dz)/(rx*rx) + float64(dy*dy)/(ry*ry)
				if d+hash(x+dx, y+dy, z+dz, 21)*0.35 < 1.05 && w.at(x+dx, y+dy, z+dz) == air {
					w.set(x+dx, y+dy, z+dz, b)
				}
			}
		}
	}
}

func (w *world) tree(x, z int, b block) {
	y := w.ground(x, z)
	r := hash(x, 7, z, w.seed)
	switch b {
	case needles:
		h := 9 + int(r*7)
		w.box(x, y, z, x, y+h-2, z, log)
		for i := 2; i <= h; i++ {
			rad := float64(h-i)*0.36 + 0.4
			if i%3 == 0 {
				rad *= 0.6
			}
			for dx := -5; dx <= 5; dx++ {
				for dz := -5; dz <= 5; dz++ {
					if math.Hypot(float64(dx), float64(dz)) <= rad && w.at(x+dx, y+i, z+dz) == air {
						w.set(x+dx, y+i, z+dz, needles)
						if hash(x+dx, i, z+dz, 8) < 0.5 && i%3 != 0 {
							w.set(x+dx, y+i+1, z+dz, snow)
						}
					}
				}
			}
		}
	case fronds:
		h, lean := 7+int(r*4), 0.0
		dir := r*2 - 1
		for i := range h {
			lean += dir * 0.09 * float64(i)
			w.set(x+int(lean), y+i, z, log)
		}
		tx, ty := x+int(lean), y+h
		w.set(tx, ty, z, fronds)
		for a := range 8 {
			s, c := math.Sincos(float64(a) * math.Pi / 4)
			for i := 1; i <= 4; i++ {
				w.set(tx+int(math.Round(c*float64(i))), ty+[]int{0, 1, 1, 0, -1}[i], z+int(math.Round(s*float64(i))), fronds)
			}
		}
	default:
		h := 5 + int(r*4)
		w.box(x, y, z, x, y+h, z, log)
		wide := 3.2 + r*1.4
		w.blob(x, y+h, z, wide, wide*0.7, b)
		w.blob(x+2, y+h-1, z+1, wide*0.7, 2, b)
		w.blob(x-2, y+h+1, z-1, wide*0.6, 1.8, b)
	}
}

// scatter calls place at random spots that satisfy the density function.
func (w *world) scatter(density func(x, z int) float64, place func(x, z int)) {
	for z := 3; z < sizeZ-6; z++ {
		for x := 6; x < sizeX-6; x++ {
			if hash(x, 99, z, w.seed) < density(x, z) {
				place(x, z)
			}
		}
	}
}
