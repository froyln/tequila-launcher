package curseforge

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
)

func TestRequests(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		switch {
		case r.Header.Get("x-api-key") != "k":
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/mods/search":
			w.Write([]byte(`{"data":[{"id":238222,"name":"JEI","summary":"Items","downloadCount":5e8,
				"links":{"websiteUrl":"https://www.curseforge.com/minecraft/mc-mods/jei"},
				"authors":[{"name":"mezz"}],"logo":{"thumbnailUrl":"https://x/t.png"},"screenshots":[]}],
				"pagination":{"totalCount":50000}}`))
		case r.URL.Path == "/categories":
			w.Write([]byte(`{"data":[{"id":2,"name":"Magic","parentCategoryId":6},{"id":3,"name":"Ores","parentCategoryId":2},{"id":1,"name":"Armor","parentCategoryId":6}]}`))
		default:
			w.Write([]byte(`{"data":[{"id":9,"displayName":"JEI 1","fileName":"jei.jar","releaseType":2,"fileDate":"2026-01-02T03:04:05.67Z",
				"fileLength":7,"downloadUrl":null,"gameVersions":["1.21","Fabric","Client","1.9","Java 21"],
				"hashes":[{"value":"md","algo":2},{"value":"sha","algo":1}],"dependencies":[{"modId":4,"relationType":3},{"modId":5,"relationType":5}]}]}`))
		}
	}))
	defer srv.Close()
	c := Client{Key: "k", BaseURL: srv.URL}

	r, err := c.Search(t.Context(), content.Query{Text: "a&b", Kind: content.Mod, Loader: "fabric", GameVersion: "1.21", Categories: []string{"1", "2"}, Offset: 30, Limit: 99})
	if err != nil || r.Total != 10000 || r.Hits[0].Title != "JEI" || r.Hits[0].Author != "mezz" || r.Hits[0].Downloads != 5e8 || r.Hits[0].Page == "" {
		t.Fatalf("got %+v, %v", r, err)
	}
	q := got.URL.Query()
	for k, want := range map[string]string{"gameId": "432", "classId": "6", "searchFilter": "a&b", "modLoaderType": "4", "gameVersion": "1.21", "categoryIds": "[1,2]", "index": "30", "pageSize": "50", "sortField": ""} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}

	cats, err := c.Categories(t.Context(), content.Mod)
	if err != nil || len(cats) != 2 || cats[0].Name != "Armor" {
		t.Fatalf("categories %+v, %v", cats, err)
	}

	v, err := c.Versions(t.Context(), "238222", "", "")
	if err != nil || len(v) != 1 {
		t.Fatalf("got %+v, %v", v, err)
	}
	if v := v[0]; v.Channel != "beta" || !slices.Equal(v.GameVersions, []string{"1.9", "1.21"}) || !slices.Equal(v.Loaders, []string{"fabric"}) ||
		v.File.SHA1 != "sha" || v.File.URL != "" || len(v.Dependencies) != 1 || !v.Dependencies[0].Required {
		t.Errorf("got %+v", v)
	}

	if _, err := (Client{Key: "wrong", BaseURL: srv.URL}).Search(t.Context(), content.Query{Kind: content.Mod}); err == nil || !strings.Contains(err.Error(), "key") {
		t.Errorf("a bad key gave %v", err)
	}
}

func TestLookup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method != http.MethodPost || r.Header.Get("x-api-key") != "k":
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/mods/files" && string(body) == `{"fileIds":[9,8]}`:
			w.Write([]byte(`{"data":[{"id":9,"modId":4,"fileName":"a.jar","downloadUrl":"https://edge.forgecdn.net/a.jar"},{"id":8,"modId":4,"fileName":"b.jar","downloadUrl":"https://forgecdn.net.evil.example/b.jar"}]}`))
		case r.URL.Path == "/mods" && string(body) == `{"modIds":[4]}`:
			w.Write([]byte(`{"data":[{"id":4,"classId":12,"name":"Faithful"}]}`))
		default:
			t.Errorf("asked for %v %s", r.URL, body)
		}
	}))
	defer srv.Close()
	f, err := Client{Key: "k", BaseURL: srv.URL}.Lookup(t.Context(), []string{"9", "8"})
	if err != nil || len(f) != 2 || f["9"].Kind != content.ResourcePack || f["9"].Project.Title != "Faithful" || f["9"].Version.File.Header["X-Api-Key"] != "k" {
		t.Fatalf("got %+v, %v", f, err)
	}
	if f["8"].Version.File.Header != nil {
		t.Error("the key goes to a stranger")
	}
	if _, err := (Client{Key: "no", BaseURL: srv.URL}).Lookup(t.Context(), []string{"9"}); err == nil || !strings.Contains(err.Error(), "key") {
		t.Errorf("a bad key gave %v", err)
	}
}

// TestUnknownLoaders checks that the site is not asked for a loader it does not
// know, as it would answer with files for others.
func TestUnknownLoaders(t *testing.T) {
	c := Client{Key: "key"}
	for _, l := range []string{"ornithe", "legacy-fabric", "babric", "rift"} {
		if r, err := c.Search(t.Context(), content.Query{Kind: content.Mod, Loader: l}); err != nil || len(r.Hits) > 0 {
			t.Error(l, r, err)
		}
		if v, err := c.Versions(t.Context(), "1", "1.12.2", l); err != nil || len(v) > 0 {
			t.Error(l, v, err)
		}
	}
}
