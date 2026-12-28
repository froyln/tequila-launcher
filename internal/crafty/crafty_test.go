package crafty

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Beans" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`{"data":{"skins":[
			{"hash":"old","texture":"AQI=","changed_at":"2021-05-30T17:36:18.780+02:00"},
			{"hash":"new","texture":"AQI=","changed_at":"2025-05-30T17:36:18.780+02:00"},
			{"hash":"secret","texture":"AQI=","hidden":true}],
			"capes":[{"name":"Mojang","texture":"AQ==","changed_at":null}]}}`))
	}))
	defer srv.Close()
	defer func(old string) { baseURL = old }(baseURL)
	baseURL = srv.URL + "/"
	h, err := Fetch(t.Context(), "Beans")
	if err != nil || len(h.Skins) != 2 || h.Skins[0].Hash != "new" || len(h.Skins[0].PNG) != 2 || len(h.Capes) != 1 || h.Capes[0].Name != "Mojang" {
		t.Fatalf("got %+v, %v", h, err)
	}
	if h, err := Fetch(t.Context(), "Nobody"); err != nil || len(h.Skins) != 0 {
		t.Fatalf("an unknown player gave %+v, %v", h, err)
	}
}

func TestLive(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	h, err := Fetch(t.Context(), "Dinnerbone")
	if err != nil || len(h.Skins) == 0 || len(h.Capes) == 0 {
		t.Fatalf("got %d skins, %d capes, %v", len(h.Skins), len(h.Capes), err)
	}
}
