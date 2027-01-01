package mojang

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWardrobe(t *testing.T) {
	var did, variant, sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, ok := strings.CutPrefix(r.URL.Path, "/texture/"); ok {
			if r.Header.Get("Authorization") != "" {
				t.Error("the token went along for a picture")
			}
			io.WriteString(w, "png of "+name)
			return
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		did = r.Method + " " + r.URL.Path
		switch r.Method {
		case http.MethodGet:
			io.WriteString(w, `{"id":"1","name":"Beans",
				"skins":[{"state":"INACTIVE","url":"http://textures.minecraft.net/texture/old","variant":"CLASSIC"},
					{"state":"ACTIVE","url":"http://textures.minecraft.net/texture/now","variant":"SLIM"}],
				"capes":[{"id":"a","state":"INACTIVE","url":"http://textures.minecraft.net/texture/one","alias":"Pan"},
					{"id":"b","state":"ACTIVE","url":"http://example.com/texture/two","alias":"Common"}]}`)
		case http.MethodPost:
			variant = r.FormValue("variant")
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			data, _ := io.ReadAll(f)
			sent = string(data)
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			sent = string(data)
		}
	}))
	defer srv.Close()
	defer func(p, x string) { profileURL, textureURL = p, x }(profileURL, textureURL)
	profileURL, textureURL = srv.URL+"/profile", srv.URL+"/texture/"

	w, err := FetchWardrobe(t.Context(), "secret")
	if err != nil || string(w.Skin) != "png of now" || !w.Slim || len(w.Capes) != 2 {
		t.Fatalf("got %+v, %v", w, err)
	}
	// An address elsewhere is not followed: only its name is used.
	if c := w.Capes[1]; c.ID != "b" || c.Name != "Common" || !c.Worn || w.Capes[0].Worn || string(c.PNG) != "png of two" {
		t.Errorf("got the cape %+v", c)
	}
	if err := WearSkin(t.Context(), "secret", []byte("skin"), true); err != nil || variant != "slim" || sent != "skin" {
		t.Errorf("sent %q as %q, %v", sent, variant, err)
	}
	if err := WearSkin(t.Context(), "secret", []byte("skin"), false); err != nil || variant != "classic" {
		t.Errorf("sent it as %q, %v", variant, err)
	}
	if err := WearCape(t.Context(), "secret", "a"); err != nil || did != "PUT /profile/capes/active" || sent != `{"capeId":"a"}` {
		t.Errorf("did %s with %s, %v", did, sent, err)
	}
	if err := WearCape(t.Context(), "secret", ""); err != nil || did != "DELETE /profile/capes/active" {
		t.Errorf("did %s, %v", did, err)
	}
	if err := WearCape(t.Context(), "wrong", "a"); err == nil {
		t.Error("nothing was said about a refusal")
	}
}
