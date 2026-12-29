// Package mojang reads Minecraft's official version metadata.
package mojang

import (
	"context"
	"time"

	"github.com/froyln/tequila-launcher/internal/web"
)

// ManifestURL is where the list of versions is. Tests replace it.
var ManifestURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"

// Release is the type of a finished version. Others are "snapshot",
// "old_beta" and "old_alpha".
const Release = "release"

// Manifest lists every Minecraft version, newest first.
type Manifest struct {
	Latest struct {
		Release  string `json:"release"`
		Snapshot string `json:"snapshot"`
	} `json:"latest"`
	Versions []Version `json:"versions"`
}

// Version points at the metadata of one Minecraft version.
type Version struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	URL         string    `json:"url"`
	SHA1        string    `json:"sha1"`
	ReleaseTime time.Time `json:"releaseTime"`
}

// FetchManifest downloads the current version list.
func FetchManifest(ctx context.Context) (Manifest, error) {
	var m Manifest
	err := web.JSON(ctx, ManifestURL, &m)
	return m, err
}
