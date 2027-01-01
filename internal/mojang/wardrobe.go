package mojang

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"github.com/froyln/tequila-launcher/internal/web"
)

// The services for the player who is signed in. Tests replace both.
var (
	profileURL = "https://api.minecraftservices.com/minecraft/profile"
	textureURL = "https://textures.minecraft.net/texture/"
)

// Cape is one that the player who is signed in owns.
type Cape struct {
	ID   string
	Name string
	Worn bool
	PNG  []byte
}

// Wardrobe is what Mojang knows about the looks of the player who is signed in.
// Unlike what other sites have seen, it is never out of date.
type Wardrobe struct {
	Skin  []byte // the one worn now, nil for none
	Slim  bool   // whether it has slim arms
	Capes []Cape // all that the player owns
}

type wardrobe struct {
	Skins []struct{ State, URL, Variant string }
	Capes []struct{ ID, State, URL, Alias string }
}

func bearer(token string) http.Header { return http.Header{"Authorization": {"Bearer " + token}} }

// FetchWardrobe asks for the skin and all capes of the player whom the token
// belongs to.
func FetchWardrobe(ctx context.Context, token string) (Wardrobe, error) {
	var r wardrobe
	var w Wardrobe
	if err := web.JSONWith(ctx, profileURL, bearer(token), &r); err != nil {
		return w, err
	}
	for _, s := range r.Skins {
		if s.State != "ACTIVE" {
			continue
		}
		data, err := texture(ctx, s.URL)
		if err != nil {
			return w, err
		}
		w.Skin, w.Slim = data, strings.EqualFold(s.Variant, "slim")
	}
	for _, c := range r.Capes {
		data, err := texture(ctx, c.URL)
		if err != nil {
			return w, err
		}
		w.Capes = append(w.Capes, Cape{ID: c.ID, Name: c.Alias, Worn: c.State == "ACTIVE", PNG: data})
	}
	return w, nil
}

// texture downloads a picture by the name at the end of its address, so that
// nothing but Mojang's own server is ever asked.
func texture(ctx context.Context, link string) ([]byte, error) {
	return web.Get(ctx, textureURL+url.PathEscape(link[strings.LastIndexByte(link, '/')+1:]), 1<<20)
}

// WearSkin gives the player a skin, which everybody then sees in the game.
func WearSkin(ctx context.Context, token string, png []byte, slim bool) error {
	variant := "classic"
	if slim {
		variant = "slim"
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	// Writing to memory cannot fail.
	_ = form.WriteField("variant", variant)
	file, _ := form.CreateFormFile("file", "skin.png")
	_, _ = file.Write(png)
	_ = form.Close()
	return change(ctx, http.MethodPost, "/skins", token, form.FormDataContentType(), body.Bytes())
}

// WearCape puts on a cape that the player owns, or none for an empty ID.
func WearCape(ctx context.Context, token, id string) error {
	if id == "" {
		return change(ctx, http.MethodDelete, "/capes/active", token, "application/json", nil)
	}
	body, err := json.Marshal(map[string]string{"capeId": id})
	if err != nil {
		return err
	}
	return change(ctx, http.MethodPut, "/capes/active", token, "application/json", body)
}

func change(ctx context.Context, method, path, token, kind string, body []byte) error {
	_, status, err := web.Send(ctx, method, profileURL+path, bearer(token), kind, body)
	if err == nil && (status < 200 || status > 299) {
		err = &web.StatusError{Host: "Minecraft", Code: status}
	}
	return err
}
