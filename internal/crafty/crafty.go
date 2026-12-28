// Package crafty asks crafty.gg which skins and capes a player has worn.
// Mojang itself only tells the current ones.
package crafty

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/froyln/tequila-launcher/internal/web"
)

// Texture is a skin or cape that a player has worn.
type Texture struct {
	Name  string // of a cape
	About string // of a cape
	Hash  string // the name of the file on Mojang's servers
	PNG   []byte
	Since time.Time // zero when unknown
}

// History is what the site has seen a player wear, newest first.
type History struct{ Skins, Capes []Texture }

type texture struct {
	Name        string
	Description string
	Hash        string
	Texture     []byte     // base64 in the response
	ChangedAt   *time.Time `json:"changed_at"`
	Hidden      bool
	Banned      bool
}

// baseURL is replaced in tests.
var baseURL = "https://api.crafty.gg/api/v2/players/"

// Fetch looks up a player by name, which must be a valid one.
func Fetch(ctx context.Context, player string) (History, error) {
	var r struct {
		Data struct{ Skins, Capes []texture }
	}
	err := web.JSON(ctx, baseURL+player, &r)
	var status *web.StatusError
	if errors.As(err, &status) && status.Code == http.StatusNotFound {
		return History{}, nil // it has never seen this player
	}
	if err != nil {
		return History{}, err
	}
	return History{tidy(r.Data.Skins), tidy(r.Data.Capes)}, nil
}

func tidy(all []texture) []Texture {
	var list []Texture
	for _, t := range all {
		if t.Hidden || t.Banned || len(t.Texture) == 0 {
			continue // the player does not want it shown, or nobody should see it
		}
		out := Texture{Name: t.Name, About: t.Description, Hash: t.Hash, PNG: t.Texture}
		if t.ChangedAt != nil {
			out.Since = *t.ChangedAt
		}
		list = append(list, out)
	}
	slices.SortStableFunc(list, func(a, b Texture) int { return b.Since.Compare(a.Since) })
	return list
}
