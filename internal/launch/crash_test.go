package launch

import (
	"strings"
	"testing"
)

func TestDiagnose(t *testing.T) {
	for _, c := range []struct {
		log string
		fix Fix
		mod string
		own bool
	}{
		{"[12:00:00] [Render thread/ERROR]: Mixin apply for mod sodium failed\njava.lang.OutOfMemoryError: Java heap space", MoreMemory, "", false},
		{"Error occurred during initialization of VM\nCould not reserve enough space for 33554432KB object heap", LessMemory, "", false},
		{"# There is insufficient memory for the Java Runtime Environment to continue.", LessMemory, "", false},
		{"java.lang.UnsupportedClassVersionError: a/B has been compiled by a more recent version of the Java Runtime (class file version 65.0)", LookAtMods, "", false},
		{"java.lang.UnsupportedClassVersionError: a/B has been compiled by a more recent version of the Java Runtime (class file version 65.0)", MojangJava, "", true},
		{"\t - Mod 'Iris' (iris) 1.7.0 requires version 0.5.8 of sodium, which is missing!", LookAtMods, "Iris", false},
		{"\t - Mod 'Iris' (iris) 1.7.0 requires any version between 1.21 and 1.21.1 of 'Minecraft' (minecraft), but only the wrong version is present: 1.20.1!", LookAtMods, "Iris", false},
		{"\tMod ID: 'jei', Requested by: 'addon', Expected range: '[15,)', Actual version: '[MISSING]'", LookAtMods, "addon", false},
		{"java.lang.RuntimeException: Could not execute entrypoint stage 'main' due to errors, provided by 'lithium' at 'x.Y'!", LookAtMods, "lithium", false},
		{"Mixin apply for mod sodium failed sodium.mixins.json:core.X", LookAtMods, "sodium", false},
		{"\tFailure message: Just Enough Items (jei) has failed to load correctly", LookAtMods, "Just Enough Items", false},
		{"# C  [nvoglv64.dll+0x1234]", NoFix, "", false},
		{"# C  [radeonsi_dri.so+0x1234]", NoFix, "", false},
		{"Error: Could not find or load main class net.minecraft.client.main.Main", RepairFiles, "", false},
	} {
		got, ok := Diagnose(strings.Split(c.log, "\n"), c.own)
		if !ok || got.Fix != c.fix || got.Mod != c.mod || got.Text == "" || strings.Contains(got.Text, "%") {
			t.Errorf("%q: got %+v, %v", c.log, got, ok)
		}
	}
	// What is not certain is not explained.
	for _, log := range []string{"", "java.lang.NullPointerException: Ticking entity", "[main/WARN]: Mod 'Iris' (iris) recommends any version of modmenu, which is missing!", "# C  [libc.so.6+0x1]"} {
		if got, ok := Diagnose(strings.Split(log, "\n"), false); ok {
			t.Errorf("%q: got %+v", log, got)
		}
	}
}

func TestBetterMemory(t *testing.T) {
	for _, c := range [][3]int{{int(MoreMemory), 4096, 6144}, {int(MoreMemory), 7168, 8192}, {int(MoreMemory), 9000, 9000}, {int(LessMemory), 4096, 3072}, {int(LessMemory), 1024, 1024}, {int(NoFix), 2048, 2048}} {
		if got := BetterMemory(Fix(c[0]), c[1], 1024, 8192); got != c[2] {
			t.Errorf("fix %d of %d MiB gives %d, not %d", c[0], c[1], got, c[2])
		}
	}
}
