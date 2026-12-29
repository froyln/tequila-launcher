package launch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEaseJava(t *testing.T) {
	file := filepath.Join(t.TempDir(), "liblwjgl64.so")
	for in, want := range map[string]string{
		"\x7fELF..\x71\xcc\x4e\x0b\x00\x00\x05\x00..": "\x7fELF..\x71\xcc\x4e\x0b\x02\x00\x05\x00..",
		"\x7fELF without it":                          "\x7fELF without it",
	} {
		if err := os.WriteFile(file, []byte(in), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := easeJava(file); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(file); string(got) != want {
			t.Errorf("%q became %q", in, got)
		}
	}
}
