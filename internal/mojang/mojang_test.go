package mojang

import (
	"encoding/base64"
	"os"
	"testing"
)

func TestLiveManifest(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	m, err := FetchManifest(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Versions) < 500 || m.Latest.Release == "" || m.Versions[0].SHA1 == "" {
		t.Fatalf("unexpected manifest: %d versions, latest %+v", len(m.Versions), m.Latest)
	}
}

func TestTextures(t *testing.T) {
	for in, want := range map[string]string{
		`{"textures":{"SKIN":{"url":"http://textures.minecraft.net/texture/abc"}}}`: "https://textures.minecraft.net/texture/abc",
		`{"textures":{"SKIN":{"url":"http://example.com/texture/abc"}}}`:            "",
		`{"textures":{}}`: "",
		`no`:              "",
	} {
		got, err := textures(base64.StdEncoding.EncodeToString([]byte(in)))
		if err == nil && got.skin != want || (err == nil) != (want != "") {
			t.Errorf("textures(%s) = %+v, %v", in, got, err)
		}
	}
	got, err := textures(base64.StdEncoding.EncodeToString([]byte(`{"textures":{
		"SKIN":{"url":"http://textures.minecraft.net/texture/a","metadata":{"model":"slim"}},
		"CAPE":{"url":"http://textures.minecraft.net/texture/b"}}}`)))
	if err != nil || !got.slim || got.cape != "https://textures.minecraft.net/texture/b" {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := FetchWorn(t.Context(), "../x"); err == nil {
		t.Error("accepted a name that is not a player name")
	}
}

func TestLiveSkin(t *testing.T) {
	if os.Getenv("TEQUILA_LIVE") == "" {
		t.Skip("set TEQUILA_LIVE=1 to use the network")
	}
	if w, err := FetchWorn(t.Context(), "jeb_"); err != nil || len(w.Skin) < 100 {
		t.Fatalf("got %d bytes, %v", len(w.Skin), err)
	}
	if _, err := FetchWorn(t.Context(), "a_name_no1_has__"); err == nil {
		t.Fatal("found a player that does not exist")
	}
}
