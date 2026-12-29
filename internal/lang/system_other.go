//go:build !windows

package lang

import (
	"cmp"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// System is the code of the language that the system is set to.
func System() string {
	if runtime.GOOS == "darwin" { // programs opened from the Dock get no LANG
		out, _ := exec.Command("defaults", "read", "-g", "AppleLanguages").Output()
		if _, rest, ok := strings.Cut(string(out), `"`); ok {
			return Match(rest)
		}
	}
	locale := cmp.Or(os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG"))
	return Match(locale)
}
