package mojang

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"

	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

var playerName = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

// ValidName reports whether a player could have this name.
func ValidName(s string) bool { return playerName.MatchString(s) }

// Worn is what a player is wearing now.
type Worn struct {
	Skin []byte
	Slim bool   // whether the skin has slim arms
	Cape []byte // nil for none
}

// FetchWorn downloads what a player is wearing now.
func FetchWorn(ctx context.Context, player string) (w Worn, err error) {
	if !ValidName(player) {
		return w, errors.New(lang.T("a player name has up to 16 letters, digits and underscores"))
	}
	var id struct {
		ID string `json:"id"`
	}
	err = web.JSON(ctx, "https://api.mojang.com/users/profiles/minecraft/"+player, &id)
	var status *web.StatusError
	if errors.As(err, &status) && (status.Code == http.StatusNotFound || status.Code == http.StatusNoContent) {
		return w, errors.New(lang.T("there is no player called %s", player))
	}
	if err != nil {
		return w, err
	}
	var profile struct {
		Properties []struct{ Name, Value string }
	}
	if err := web.JSON(ctx, "https://sessionserver.mojang.com/session/minecraft/profile/"+url.PathEscape(id.ID), &profile); err != nil {
		return w, err
	}
	for _, p := range profile.Properties {
		if p.Name == "textures" {
			links, err := textures(p.Value)
			if err != nil {
				return w, err
			}
			if w.Slim = links.slim; links.cape != "" {
				if w.Cape, err = web.Get(ctx, links.cape, 1<<20); err != nil {
					return w, err
				}
			}
			w.Skin, err = web.Get(ctx, links.skin, 1<<20)
			return w, err
		}
	}
	return w, errNoSkin
}

var errNoSkin error = lang.Error("this player has no skin of their own")

type links struct {
	skin, cape string // addresses, without a cape the second is empty
	slim       bool
}

// textures finds the addresses in a profile's "textures" property.
func textures(property string) (l links, err error) {
	data, err := base64.StdEncoding.DecodeString(property)
	if err != nil {
		return l, err
	}
	var v struct {
		Textures struct {
			Skin struct {
				URL      string
				Metadata struct{ Model string }
			}
			Cape struct{ URL string }
		}
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return l, err
	}
	if v.Textures.Skin.URL == "" {
		return l, errNoSkin
	}
	l.slim = v.Textures.Skin.Metadata.Model == "slim"
	if l.skin, err = secure(v.Textures.Skin.URL); err == nil && v.Textures.Cape.URL != "" {
		l.cape, err = secure(v.Textures.Cape.URL)
	}
	return l, err
}

// secure checks that an address is on Mojang's server for pictures.
func secure(link string) (string, error) {
	u, err := url.Parse(link)
	if err != nil || u.Host != "textures.minecraft.net" {
		return "", errors.New(lang.T("the skin is at an unexpected address"))
	}
	u.Scheme = "https" // the service still hands out http links
	return u.String(), nil
}
