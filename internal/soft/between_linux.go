package soft

/*
#cgo CFLAGS: -O3
#include <stdint.h>
#include <string.h>

// The compiler turns this into instructions that do many values at once, for
// which Go has no way yet. It is most of the work while a whole window changes.
static void between(uint8_t *restrict to, int stride, const uint8_t *restrict a, const uint8_t *restrict b, const uint16_t *share, int rows, int n) {
	for (int y = 0; y < rows; y++, to += stride) {
		uint16_t k = share[y], l = 256 - k;
		for (int i = 0; i < n; i++) to[i] = (uint16_t)(a[i] * k + b[i] * l + 128) >> 8;
	}
}

static void over(uint8_t *to, const uint8_t *from, int k, int n) {
	uint16_t a = k, b = 256 - k;
	for (int i = 0; i < n; i++) to[i] = (uint16_t)(from[i] * a + to[i] * b + 128) >> 8;
}

static void swap_row(uint8_t *to, const uint8_t *from, int n) {
	uint32_t *t = (uint32_t *)to;
	const uint32_t *f = (const uint32_t *)from;
	for (int i = 0; i < n; i++) t[i] = (f[i] & 0xff00ff00) | (f[i] >> 16 & 0xff) | (f[i] & 0xff) << 16;
}

typedef struct { int32_t from, to; uint32_t first, mid, last; } weight;

static inline uint32_t pixel(const uint8_t *p) {
	uint32_t v;
	memcpy(&v, p, 4);
	return v;
}

// widen does two of the four values of a pixel in one number.
static void widen(uint8_t *to, const uint8_t *from, const weight *w, int n) {
	for (int i = 0; i < n; i++) {
		uint32_t a = pixel(from + w[i].from * 4), b = pixel(from + w[i].to * 4), k = w[i].first >> 8, l = 256 - k;
		uint32_t even = ((a & 0xff00ff) * k + (b & 0xff00ff) * l + 0x800080) >> 8 & 0xff00ff;
		uint32_t odd = ((a >> 8 & 0xff00ff) * k + (b >> 8 & 0xff00ff) * l + 0x800080) & 0xff00ff00;
		even |= odd;
		memcpy(to + i * 4, &even, 4);
	}
}
*/
import "C"

import "unsafe"

// between writes a row for each share, stride bytes after the one before. A share
// is how many parts of 256 are of a. The rest is of b.
func between(to []byte, stride int, a, b []byte, shares []uint16) {
	_ = to[stride*(len(shares)-1)+len(a)-1]
	C.between((*C.uint8_t)(&to[0]), C.int(stride), (*C.uint8_t)(&a[0]), (*C.uint8_t)(&b[0]), (*C.uint16_t)(unsafe.Pointer(&shares[0])), C.int(len(shares)), C.int(len(a)))
}

// widen makes a row as wide as on screen, each pixel out of two.
func widen(to, from []byte, across []weight) {
	_ = to[len(across)*4-1]
	_ = from[max(across[0].to, across[len(across)-1].to)*4+3]
	C.widen((*C.uint8_t)(&to[0]), (*C.uint8_t)(&from[0]), (*C.weight)(unsafe.Pointer(&across[0])), C.int(len(across)))
}

// over puts k parts of 256 of a row over another.
func over(to, from []byte, k uint32) {
	if len(to) > 0 {
		_ = from[len(to)-1]
		C.over((*C.uint8_t)(&to[0]), (*C.uint8_t)(&from[0]), C.int(k), C.int(len(to)))
	}
}

// swapRow changes the places of red and blue.
func swapRow(to, from []byte) {
	if len(from) > 0 {
		_ = to[len(from)-1]
		C.swap_row((*C.uint8_t)(&to[0]), (*C.uint8_t)(&from[0]), C.int(len(from)/4))
	}
}
