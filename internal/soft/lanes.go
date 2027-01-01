//go:build linux || windows

package soft

import "encoding/binary"

// These do the same as the C functions, which TestLanes checks, for where there is
// no C compiler. Every other byte of a word has room to be multiplied, so a
// number does four values at once.

const (
	lanes = 0x00ff00ff00ff00ff
	round = 0x0080008000800080
)

// blend8 has k parts of 256 of a and the rest of b, for 8 values.
func blend8(a, b, k uint64) uint64 {
	l := 256 - k
	even := ((a&lanes)*k + (b&lanes)*l + round) >> 8 & lanes
	odd := ((a>>8&lanes)*k + (b>>8&lanes)*l + round) &^ lanes
	return even | odd
}

func blend4(a, b uint32, k uint64) uint32 { return uint32(blend8(uint64(a), uint64(b), k)) }

func goBetween(to []byte, stride int, a, b []byte, shares []uint16) {
	for y, share := range shares {
		goMix(to[y*stride:][:len(a)], a, b, uint64(share))
	}
}

func goOver(to, from []byte, k uint32) { goMix(to, from, to, uint64(k)) }

// goMix works on whole pixels.
func goMix(to, a, b []byte, k uint64) {
	le := binary.LittleEndian
	for len(to) >= 8 && len(a) >= 8 && len(b) >= 8 {
		le.PutUint64(to, blend8(le.Uint64(a), le.Uint64(b), k))
		to, a, b = to[8:], a[8:], b[8:]
	}
	if len(to) >= 4 {
		le.PutUint32(to, blend4(le.Uint32(a), le.Uint32(b), k))
	}
}

func goWiden(to, from []byte, across []weight) {
	for i := range across {
		w := &across[i]
		binary.LittleEndian.PutUint32(to[i*4:], blend4(u32(from[w.from*4:]), u32(from[w.to*4:]), uint64(w.first>>8)))
	}
}

func goSwapRow(to, from []byte) {
	le := binary.LittleEndian
	for len(from) >= 8 && len(to) >= 8 {
		v := le.Uint64(from)
		le.PutUint64(to, v&0xff00ff00ff00ff00|v>>16&0xff000000ff|v&0xff000000ff<<16)
		to, from = to[8:], from[8:]
	}
	if len(from) >= 4 {
		v := le.Uint32(from)
		le.PutUint32(to, v&0xff00ff00|v>>16&0xff|v&0xff<<16)
	}
}
