package modrinth

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
)

func TestRequests(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		if r.URL.Path == "/search" {
			w.Write([]byte(`{"hits":[{"project_id":"A","title":"Sodium","icon_url":null}],"total_hits":7}`))
			return
		}
		w.Write([]byte(`[{"id":"V","files":[{"filename":"src.jar"},{"filename":"mod.jar","primary":true}]}]`))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL}

	r, err := c.Search(t.Context(), content.Query{Text: "a&b", Kind: content.Mod, Loader: "fabric", Categories: []string{"magic"}, Sort: content.Downloads, Offset: 20})
	if err != nil || r.Total != 7 || r.Hits[0].Title != "Sodium" {
		t.Fatalf("got %+v, %v", r, err)
	}
	q := got.URL.Query()
	if q.Get("query") != "a&b" || q.Get("offset") != "20" ||
		q.Get("facets") != `[["project_type:mod"],["categories:fabric"],["categories:magic"]]` || q.Get("index") != "downloads" {
		t.Fatalf("query = %v", q)
	}

	v, err := c.Versions(t.Context(), "a/b", "1.21.1", "")
	if err != nil {
		t.Fatal(err)
	}
	if f := v[0].File; f.Name != "mod.jar" {
		t.Fatalf("primary file = %+v", f)
	}
	if got.URL.EscapedPath() != "/project/a%2Fb/version" || got.URL.Query().Get("game_versions") != `["1.21.1"]` {
		t.Fatalf("request = %v", got.URL)
	}
}

func TestLookup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/version_files" && string(body) == `{"hashes":["aa","bb","cc"],"algorithm":"sha1"}`:
			w.Write([]byte(`{"aa":{"id":"v1","project_id":"P","name":"One","files":[{"filename":"a.jar"}]},"bb":{"id":"v2","project_id":"P"}}`))
		case r.URL.Path == "/projects" && r.URL.Query().Get("ids") == `["P"]`:
			w.Write([]byte(`[{"id":"P","slug":"pea","project_type":"mod","title":"Pea"}]`))
		default:
			t.Errorf("asked for %v %s", r.URL, body)
		}
	}))
	defer srv.Close()
	f, err := Client{BaseURL: srv.URL}.Lookup(t.Context(), []string{"aa", "bb", "cc"})
	if err != nil || len(f) != 2 || f["aa"].Project.Title != "Pea" || f["aa"].Kind != content.Mod || f["aa"].Version.File.Name != "a.jar" {
		t.Fatalf("got %+v, %v", f, err)
	}
}

func TestNewest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/version_files/update" || string(body) != `{"hashes":["aa","bb"],"algorithm":"sha1","game_versions":["1.21.1"],"loaders":["fabric"]}` {
			t.Errorf("asked for %v %s", r.URL, body)
		}
		w.Write([]byte(`{"aa":{"id":"v1","project_id":"P"}}`))
	}))
	defer srv.Close()
	got, err := Client{BaseURL: srv.URL}.Newest(t.Context(), []string{"aa", "bb"}, "1.21.1", []string{"fabric"})
	if err != nil || len(got) != 1 || got["aa"].Version.ID != "v1" || got["aa"].Project.ID != "P" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestLive(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	var c Client
	r, err := c.Search(t.Context(), content.Query{Text: "sodium", Kind: content.Mod, Loader: "fabric", GameVersion: "1.21.1", Limit: 5})
	if err != nil || len(r.Hits) == 0 {
		t.Fatalf("got %+v, %v", r, err)
	}
	v, err := c.Versions(t.Context(), r.Hits[0].ID, "1.21.1", "fabric")
	if err != nil || len(v) == 0 {
		t.Fatalf("got %d versions, %v", len(v), err)
	}
	if f := v[0].File; f.SHA512 == "" || f.Size == 0 {
		t.Fatalf("primary file = %+v", f)
	}
	for _, k := range c.Kinds() {
		cats, err := c.Categories(t.Context(), k)
		if err != nil || len(cats) < 5 {
			t.Errorf("%s: %d categories, %v", k, len(cats), err)
			continue
		}
		r, err := c.Search(t.Context(), content.Query{Kind: k, Categories: []string{cats[0].ID}, Sort: content.Updated, Limit: 3})
		if err != nil || r.Total == 0 {
			t.Errorf("%s in %s: %d results, %v", k, cats[0].ID, r.Total, err)
		}
	}
}
