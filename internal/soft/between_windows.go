package soft

// The launcher is built without C for Windows.

func between(to []byte, stride int, a, b []byte, shares []uint16) {
	goBetween(to, stride, a, b, shares)
}
func widen(to, from []byte, across []weight) { goWiden(to, from, across) }
func over(to, from []byte, k uint32)         { goOver(to, from, k) }
func swapRow(to, from []byte)                { goSwapRow(to, from) }
