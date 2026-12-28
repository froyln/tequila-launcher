package launch

import (
	"os"
	"testing"

	"github.com/froyln/tequila-launcher/internal/core"
)

// TestFullNumber completes the versions that modpacks give.
func TestFullNumber(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	for _, c := range []struct {
		l                  core.Loader
		game, number, want string
	}{
		{core.Forge, "1.20.1", "47.2.0", "1.20.1-47.2.0"},
		{core.Forge, "1.20.1", "1.20.1-47.2.0", "1.20.1-47.2.0"},
		{core.Forge, "1.7.10", "10.13.4.1614", "1.7.10-10.13.4.1614-1.7.10"},
		{core.NeoForge, "1.20.1", "47.1.106", "1.20.1-47.1.106"},
		{core.NeoForge, "1.21.1", "21.1.268", "21.1.268"},
		{core.Fabric, "1.21.1", "0.18.5", "0.18.5"},
	} {
		if got, err := fullNumber(t.Context(), c.l, c.game, c.number); err != nil || got != c.want {
			t.Errorf("%s %s: %q, %v", c.l, c.number, got, err)
		}
	}
}
