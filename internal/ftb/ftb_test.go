package ftb

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
)

func TestRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.String() {
		case "/search/30?term=sky+x":
			w.Write([]byte(`{"packs":[4,5]}`))
		case "/4":
			w.Write([]byte(`{"id":4,"name":"Sky","slug":"sky","art":[{"url":"i","type":"square"},{"url":"b","type":"splash"}],"versions":[
				{"id":1,"name":"1.0","released":10,"targets":[{"name":"minecraft","version":"1.18.2","type":"game"},{"name":"forge","version":"40","type":"modloader"}]},
				{"id":2,"name":"1.1","released":20},{"id":3,"name":"secret","released":30,"private":true}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL}
	r, err := c.Search(t.Context(), content.Query{Text: "sky x", Limit: 30})
	if err != nil || len(r.Hits) != 1 || r.Hits[0].Icon != "i" || r.Hits[0].Banner != "b" {
		t.Fatalf("got %+v, %v", r, err)
	}
	v, err := c.Versions(t.Context(), "4", "", "")
	if err != nil || len(v) != 2 || v[0].Name != "1.1" || v[1].GameVersions[0] != "1.18.2" || v[1].Loaders[0] != "forge" {
		t.Fatalf("got %+v, %v", v, err)
	}
	if _, err := c.Search(t.Context(), content.Query{Text: "nothing", Limit: 30}); err == nil {
		t.Fatal("no error for a failed search")
	}
}

func TestLive(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	for _, text := range []string{"", "sky"} {
		r, err := Client{}.Search(t.Context(), content.Query{Text: text, Limit: 12})
		if err != nil || len(r.Hits) == 0 || r.Hits[0].Icon == "" {
			t.Fatalf("%q: got %+v, %v", text, r, err)
		}
	}
}
