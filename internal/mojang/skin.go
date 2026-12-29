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

// FetchSkin downloads the skin that a player is wearing now.
func FetchSkin(ctx context.Context, player string) ([]byte, error) {
	if !ValidName(player) {
		return nil, errors.New(lang.T("a player name has up to 16 letters, digits and underscores"))
	}
	var id struct {
		ID string `json:"id"`
	}
	err := web.JSON(ctx, "https://api.mojang.com/users/profiles/minecraft/"+player, &id)
	var status *web.StatusError
	if errors.As(err, &status) && (status.Code == http.StatusNotFound || status.Code == http.StatusNoContent) {
		return nil, errors.New(lang.T("there is no player called %s", player))
	}
	if err != nil {
		return nil, err
	}
	var profile struct {
		Properties []struct{ Name, Value string }
	}
	if err := web.JSON(ctx, "https://sessionserver.mojang.com/session/minecraft/profile/"+url.PathEscape(id.ID), &profile); err != nil {
		return nil, err
	}
	for _, p := range profile.Properties {
		if p.Name == "textures" {
			link, err := skinURL(p.Value)
			if err != nil {
				return nil, err
			}
			return web.Get(ctx, link, 1<<20)
		}
	}
	return nil, errNoSkin
}

var errNoSkin error = lang.Error("this player has no skin of their own")

// skinURL finds the address of the skin in a profile's "textures" property.
func skinURL(property string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(property)
	if err != nil {
		return "", err
	}
	var v struct {
		Textures struct {
			Skin struct{ URL string }
		}
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return "", err
	}
	if v.Textures.Skin.URL == "" {
		return "", errNoSkin
	}
	u, err := url.Parse(v.Textures.Skin.URL)
	if err != nil || u.Host != "textures.minecraft.net" {
		return "", errors.New(lang.T("the skin is at an unexpected address"))
	}
	u.Scheme = "https" // the service still hands out http links
	return u.String(), nil
}
