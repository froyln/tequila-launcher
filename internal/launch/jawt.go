package launch

import (
	"bytes"
	"os"
)

// oldJava is how a library for Linux asks for symbols of version
// SUNWprivate_1.1: the hash of that name, then flags that say it is a must.
var oldJava = []byte{0x71, 0xcc, 0x4e, 0x0b, 0, 0}

// easeJava lets LWJGL 2 for Linux start on Java 11 and newer. It asks libjawt.so
// for symbols of a version whose name Java has dropped since, although the
// symbols are still there. This marks the version as optional.
func easeJava(library string) error {
	data, err := os.ReadFile(library)
	if err != nil || bytes.Count(data, oldJava) != 1 {
		return err
	}
	data[bytes.Index(data, oldJava)+4] = 2 // VER_FLG_WEAK
	return os.WriteFile(library, data, 0o600)
}
