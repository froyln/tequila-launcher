package mojang

import (
	"os"
	"testing"
)

func TestLiveManifest(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	m, err := FetchManifest(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Versions) < 500 || m.Latest.Release == "" || m.Versions[0].SHA1 == "" {
		t.Fatalf("unexpected manifest: %d versions, latest %+v", len(m.Versions), m.Latest)
	}
}
