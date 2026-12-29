package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
)

func TestGet(t *testing.T) {
	calls := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls[r.URL.Path]++
		if r.UserAgent() != UserAgent {
			t.Errorf("User-Agent = %q", r.UserAgent())
		}
		switch r.URL.Path {
		case "/flaky":
			if calls[r.URL.Path] == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.Write([]byte("ok"))
		case "/limited":
			w.Header().Set("X-Ratelimit-Reset", "55")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/big":
			w.Write(make([]byte, 100))
		}
	}))
	defer srv.Close()

	if data, err := Get(context.Background(), srv.URL+"/flaky", 10); err != nil || string(data) != "ok" {
		t.Errorf("flaky: %q, %v", data, err)
	}
	for path, code := range map[string]int{"/limited": 429, "/missing": 404} {
		_, err := Get(context.Background(), srv.URL+path, 10)
		var se *StatusError
		if !errors.As(err, &se) || se.Code != code || calls[path] != 1 {
			t.Errorf("%s: %v after %d calls", path, err, calls[path])
		}
	}
	if _, err := Get(context.Background(), srv.URL+"/big", 10); err == nil {
		t.Error("oversized response accepted")
	}
}

// TestRedirect follows servers that send the launcher elsewhere.
func TestRedirect(t *testing.T) {
	var seen http.Header
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header
		w.Write([]byte("{}"))
	}))
	defer other.Close()
	to := ""
	first := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/done" {
			seen = r.Header
			w.Write([]byte("{}"))
			return
		}
		http.Redirect(w, r, to, http.StatusTemporaryRedirect)
	})
	plain, safe := httptest.NewServer(first), httptest.NewTLSServer(first)
	defer plain.Close()
	defer safe.Close()

	key := http.Header{"X-Api-Key": {"secret"}}
	file := filepath.Join(t.TempDir(), "file")
	for _, c := range []struct{ to, key string }{{"/done", "secret"}, {other.URL, ""}} {
		to = c.to
		var v any
		if err := JSONWith(t.Context(), plain.URL, key, &v); err != nil || seen.Get("X-Api-Key") != c.key || seen.Get("User-Agent") != UserAgent {
			t.Errorf("to %s: %v, sent %v", c.to, err, seen)
		}
		seen = nil
		if err := SaveWith(t.Context(), plain.URL, map[string]string{"X-Api-Key": "secret"}, file, "", func(int64) {}); err != nil || seen.Get("X-Api-Key") != c.key {
			t.Errorf("file to %s: %v, sent %v", c.to, err, seen)
		}
	}
	to, seen = other.URL, nil
	if _, _, err := Post(t.Context(), plain.URL, "text/plain", []byte("secret")); err == nil || seen != nil {
		t.Errorf("another site got what was sent: %v", err)
	}

	old := client.Transport
	client.Transport = safe.Client().Transport
	defer func() { client.Transport = old }()
	if _, err := Get(t.Context(), safe.URL, 10); err == nil || seen != nil {
		t.Errorf("went on without encryption: %v", err)
	}
	if _, err := Get(Offline(t.Context()), other.URL, 10); err == nil || seen != nil {
		t.Errorf("asked although offline: %v", err)
	}

	for link, want := range map[string]string{"https://edge.forgecdn.net/a": "forgecdn.net", "https://API.CurseForge.com:443": "curseforge.com", "http://localhost:80": "localhost", "http://127.0.0.1:5": "127.0.0.1:5", "http://[::1]:5": "[::1]:5"} {
		if u, err := url.Parse(link); err != nil || site(u) != want {
			t.Errorf("%s belongs to %q", link, site(u))
		}
	}
}
