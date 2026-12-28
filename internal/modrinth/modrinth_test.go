package modrinth

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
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

	r, err := c.Search(t.Context(), Query{Text: "a&b", Type: Mod, Loader: "fabric", Offset: 20})
	if err != nil || r.Total != 7 || r.Hits[0].Title != "Sodium" {
		t.Fatalf("got %+v, %v", r, err)
	}
	q := got.URL.Query()
	if q.Get("query") != "a&b" || q.Get("offset") != "20" ||
		q.Get("facets") != `[["project_type:mod"],["categories:fabric"]]` {
		t.Fatalf("query = %v", q)
	}

	v, err := c.Versions(t.Context(), "a/b", "1.21.1", "")
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := v[0].PrimaryFile(); !ok || f.Name != "mod.jar" {
		t.Fatalf("primary file = %+v", f)
	}
	if got.URL.EscapedPath() != "/project/a%2Fb/version" || got.URL.Query().Get("game_versions") != `["1.21.1"]` {
		t.Fatalf("request = %v", got.URL)
	}
}

func TestLive(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	var c Client
	r, err := c.Search(t.Context(), Query{Text: "sodium", Type: Mod, Loader: "fabric", GameVersion: "1.21.1", Limit: 5})
	if err != nil || len(r.Hits) == 0 {
		t.Fatalf("got %+v, %v", r, err)
	}
	v, err := c.Versions(t.Context(), r.Hits[0].ID, "1.21.1", "fabric")
	if err != nil || len(v) == 0 {
		t.Fatalf("got %d versions, %v", len(v), err)
	}
	if f, ok := v[0].PrimaryFile(); !ok || f.Hashes.SHA512 == "" || f.Size == 0 {
		t.Fatalf("primary file = %+v", f)
	}
}
