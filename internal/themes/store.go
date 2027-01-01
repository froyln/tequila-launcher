package themes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// Store is where the themes of the community are, a public repository that only
// has what its owner has accepted. Page is the same for people.
const Page = "https://github.com/froyln/tequila-themes"

var storeURL = "https://raw.githubusercontent.com/froyln/tequila-themes/main/" // tests replace it

// Offer is a theme that can be installed. It has all of theme.json, so it can be
// shown in its own colours before anything else is downloaded.
type Offer struct {
	Theme
	sums map[string]string // SHA-256 of its files, by name
}

// Offers lists what the community has made. What this launcher cannot use, such
// as themes for a newer version, is left out.
func Offers(ctx context.Context) ([]Offer, error) {
	data, err := web.Get(ctx, storeURL+"index.json", 8<<20)
	if err != nil {
		return nil, err
	}
	var index struct {
		Themes []struct {
			Theme json.RawMessage   `json:"theme"`
			Files map[string]string `json:"files"`
		} `json:"themes"`
	}
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, errors.New(lang.T("the list of themes cannot be read"))
	}
	var list []Offer
	seen := map[string]bool{}
	for _, e := range index.Themes {
		t, err := Parse(e.Theme)
		if err != nil || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		list = append(list, Offer{t, e.Files})
	}
	return list, nil
}

// Install downloads a theme of the community, or its newest version.
func Install(ctx context.Context, d core.Dir, o Offer) (Theme, error) {
	get := func(name string, most int64) ([]byte, error) {
		data, err := web.Get(ctx, storeURL+"themes/"+url.PathEscape(o.ID)+"/"+name, most)
		if err != nil {
			return nil, err
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != o.sums[name] {
			return nil, errors.New(lang.T("the theme has just changed. Look for themes again"))
		}
		return data, nil
	}
	text, err := get(file, maxText)
	if err != nil {
		return o.Theme, err
	}
	t, err := Parse(text)
	if err != nil {
		return t, err
	}
	if t.ID != o.ID { // or it could replace another one
		return t, errors.New(lang.T("the theme has a wrong value for %s", "id"))
	}
	var picture []byte
	if t.Background != nil {
		if picture, err = get(t.Background.Picture, maxPicture); err != nil {
			return t, err
		}
	}
	return install(d, text, picture)
}
