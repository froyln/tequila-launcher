package launch

import (
	"regexp"
	"strings"
	"sync"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// Fix is what would help after a crash.
type Fix int

const (
	NoFix      Fix = iota
	MoreMemory     // the instance has too little
	LessMemory     // the computer does not have as much as the instance asks for
	LookAtMods
	MojangJava // instead of the user's own
	RepairFiles
)

// Crash is why a game has stopped.
type Crash struct {
	Text string
	Fix  Fix
	// Mod is the name or ID of the mod it is about, if that is known.
	Mod string
}

// sign is something in a log that is only there for one reason. In why, %s is
// the mod, which is the first group of the pattern.
type sign struct {
	log *regexp.Regexp
	why string
	fix Fix
}

// The signs, with those that say most about the reason first: a game that runs
// out of memory, for example, often blames some mod as well. Only what is
// certain is here, as a wrong explanation is worse than none.
// They are compiled at the first crash, not at every start.
var signs = sync.OnceValue(func() []sign {
	return []sign{
		{regexp.MustCompile(`OutOfMemoryError: (?:Java heap space|GC overhead limit exceeded)`),
			"Minecraft ran out of memory. Mods and large worlds need more of it.", MoreMemory},
		{regexp.MustCompile(`insufficient memory for the Java Runtime Environment|Could not reserve enough space|Cannot allocate memory|os::commit_memory.* failed`),
			"Your computer did not have as much free memory as this instance asks for. Close other programs, or give it less.", LessMemory},
		{regexp.MustCompile(`has been compiled by a more recent version of the Java Runtime`), newJava, LookAtMods},

		// What the loaders say before the game starts.
		{regexp.MustCompile(`[Mm]od '([^']+)' .*(?:requires|depends on) .*(?:which is missing|is missing!)`),
			"%s needs another mod that is not there. The log says which one.", LookAtMods},
		{regexp.MustCompile(`[Mm]od '([^']+)' .*(?:requires|is incompatible with|breaks|conflicts with) `),
			"%s does not go together with the version of Minecraft or of another mod.", LookAtMods},
		{regexp.MustCompile(`Mod ID: '[^']+', Requested by: '([^']+)', .*\[MISSING\]`),
			"%s needs another mod that is not there. The log says which one.", LookAtMods},
		{regexp.MustCompile(`Mod ID: '[^']+', Requested by: '([^']+)', Expected range:`),
			"%s needs another version of Minecraft or of a mod. The log says which one.", LookAtMods},
		{regexp.MustCompile(`DuplicateModsFoundException|Found duplicate mods|Found a duplicate mod`),
			"A mod is there twice. Keep only one of the two files.", LookAtMods},

		// Mods that fail while the game starts.
		{regexp.MustCompile(`Could not execute entrypoint stage '[^']*' due to errors, provided by '([^']+)'`), broken, LookAtMods},
		{regexp.MustCompile(`Mixin apply for mod ([\w-]+) failed`), broken, LookAtMods},
		{regexp.MustCompile(`Failed to create mod instance\. ModID: ([\w-]+)`), broken, LookAtMods},
		{regexp.MustCompile(`Failure message: (.+?) \([\w-]+\) has failed to load correctly`), broken, LookAtMods},

		{regexp.MustCompile(`GLFW error 6554[23]|Pixel format not accelerated|does not appear to support OpenGL|# C +\[(?:nvoglv|ig\d+icd|ig\w+icd|atio6axx|atioglxx|libnvidia-|libGLX_nvidia|\w*_dri\.so|libgallium)`),
			"The graphics driver failed or is too old. Install the newest one from the maker of your graphics card.", NoFix},
		{regexp.MustCompile(`Could not find or load main class|Invalid or corrupt jarfile|zip END header not found|invalid LOC header`),
			"A file of the game or of a mod is damaged. Repairing fetches those of the game again.", RepairFiles},
	}
})

const (
	broken  = "%s failed while the game was starting. It may be made for another version, or not go together with another mod. Update it, or turn it off to see whether that helps."
	newJava = "A mod is made for a newer Java, and so for a newer version of Minecraft."
)

// Diagnose explains why a game has stopped, from what it wrote. It returns false
// if there is nothing it is certain about. ownJava is whether the instance runs
// with a Java that the user chose.
func Diagnose(lines []string, ownJava bool) (Crash, bool) {
	for _, s := range signs() {
		for _, line := range lines {
			m := s.log.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			if s.why == newJava && ownJava {
				return Crash{Text: lang.T("The Java chosen for this instance is too old for it."), Fix: MojangJava}, true
			}
			if len(m) > 1 {
				mod := strings.TrimSpace(m[1])
				return Crash{Text: lang.T(s.why, mod), Fix: s.fix, Mod: mod}, true
			}
			return Crash{Text: lang.T(s.why), Fix: s.fix}, true
		}
	}
	return Crash{}, false
}

// BetterMemory is how much to give an instance after a crash, or what it has if
// it cannot have more or less. All are in MiB.
func BetterMemory(fix Fix, now, least, most int) int {
	const step = 1024
	switch fix {
	case MoreMemory:
		return max(min(now+2*step, most), now)
	case LessMemory:
		return min(max(now-step, least), now)
	}
	return now
}
