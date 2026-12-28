package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
