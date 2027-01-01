package scene

import "math"

type vec struct{ x, y, z float64 }

func (a vec) add(b vec) vec       { return vec{a.x + b.x, a.y + b.y, a.z + b.z} }
func (a vec) mul(b vec) vec       { return vec{a.x * b.x, a.y * b.y, a.z * b.z} }
func (a vec) scale(s float64) vec { return vec{a.x * s, a.y * s, a.z * s} }
func (a vec) dot(b vec) float64   { return a.x*b.x + a.y*b.y + a.z*b.z }
func (a vec) unit() vec           { return a.scale(1 / math.Sqrt(a.dot(a))) }
func (a vec) cross(b vec) vec {
	return vec{a.y*b.z - a.z*b.y, a.z*b.x - a.x*b.z, a.x*b.y - a.y*b.x}
}

func mix(a, b vec, t float64) vec { return a.scale(1 - t).add(b.scale(t)) }

func clamp(x float64) float64 { return min(max(x, 0), 1) }

func smooth(lo, hi, x float64) float64 {
	t := clamp((x - lo) / (hi - lo))
	return t * t * (3 - 2*t)
}

// decay is close to math.Exp(-x) for x of zero or more, and much quicker.
func decay(x float64) float64 {
	r := max(1-x/256, 0)
	for range 8 {
		r *= r
	}
	return r
}

// power is math.Pow for whole numbers, which it is much slower at.
func power(x float64, n int) float64 {
	r := 1.0
	for ; n > 0; n >>= 1 {
		if n&1 == 1 {
			r *= x
		}
		x *= x
	}
	return r
}

// hex converts an sRGB colour to linear light.
func hex(v uint32) vec {
	f := func(c uint32) float64 { return math.Pow(float64(c&0xff)/255, 2.2) }
	return vec{f(v >> 16), f(v >> 8), f(v)}
}

// hash returns a repeatable pseudo-random number in [0, 1).
func hash(x, y, z int, seed uint64) float64 {
	h := seed ^ uint64(int64(x))*0x9e3779b97f4a7c15 ^ uint64(int64(y))*0xc2b2ae3d27d4eb4f ^ uint64(int64(z))*0x165667b19e3779f9
	h ^= h >> 31
	h *= 0xbf58476d1ce4e5b9
	h ^= h >> 29
	h *= 0x94d049bb133111eb
	h ^= h >> 32
	return float64(h>>11) / (1 << 53)
}

// noise is smooth value noise in [0, 1].
func noise(x, y float64, seed uint64) float64 {
	fx, fy := math.Floor(x), math.Floor(y)
	ix, iy := int(fx), int(fy)
	u, v := x-fx, y-fy
	u, v = u*u*(3-2*u), v*v*(3-2*v)
	a := hash(ix, iy, 0, seed)*(1-u) + hash(ix+1, iy, 0, seed)*u
	b := hash(ix, iy+1, 0, seed)*(1-u) + hash(ix+1, iy+1, 0, seed)*u
	return a*(1-v) + b*v
}

// fbm layers four octaves of noise. The result is in [0, 1].
func fbm(x, y float64, seed uint64) float64 {
	sum, amp := 0.0, 0.5
	for i := range uint64(4) {
		sum += amp * noise(x, y, seed+i)
		x, y, amp = x*2.03, y*2.03, amp/2
	}
	return sum / 0.9375
}
