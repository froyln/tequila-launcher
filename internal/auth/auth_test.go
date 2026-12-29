package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSignIn(t *testing.T) {
	var challenge string
	problem := ""
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if problem == "expired" {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"invalid_grant"}`)
			return
		}
		if r.FormValue("grant_type") == "authorization_code" {
			sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if r.FormValue("code") != "abc" || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				t.Error("the code or its proof is wrong")
			}
		} else if r.FormValue("refresh_token") != "again" {
			t.Error("the wrong secret was sent")
		}
		io.WriteString(w, `{"access_token":"ms","refresh_token":"again"}`)
	})
	mux.HandleFunc("/xbox", func(w http.ResponseWriter, r *http.Request) {
		if body, _ := io.ReadAll(r.Body); !strings.Contains(string(body), `"d=ms"`) {
			t.Errorf("Xbox got %s", body)
		}
		io.WriteString(w, `{"Token":"xbl"}`)
	})
	mux.HandleFunc("/xsts", func(w http.ResponseWriter, r *http.Request) {
		if problem == "child" {
			w.WriteHeader(401)
			io.WriteString(w, `{"XErr":2148916238}`)
			return
		}
		io.WriteString(w, `{"Token":"xsts","DisplayClaims":{"xui":[{"uhs":"hash"}]}}`)
	})
	mux.HandleFunc("/authentication/login_with_xbox", func(w http.ResponseWriter, r *http.Request) {
		if body, _ := io.ReadAll(r.Body); !strings.Contains(string(body), "XBL3.0 x=hash;xsts") {
			t.Errorf("Minecraft got %s", body)
		}
		if problem == "unapproved" {
			w.WriteHeader(403)
			return
		}
		io.WriteString(w, `{"access_token":"mc"}`)
	})
	mux.HandleFunc("/minecraft/profile", func(w http.ResponseWriter, r *http.Request) {
		if problem == "not owned" || r.Header.Get("Authorization") != "Bearer mc" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, `{"id":"0123","name":"Beans"}`)
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if problem == "down "+r.URL.Path {
			w.WriteHeader(503)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	defer srv.Close()
	loginURL, xboxURL, xstsURL, minecraftURL, ClientID = srv.URL+"/", srv.URL+"/xbox", srv.URL+"/xsts", srv.URL+"/", "id"

	s, err := SignIn(t.Context(), func(page string) {
		u, err := url.Parse(page)
		if err != nil {
			t.Error(err)
			return
		}
		q := u.Query()
		challenge = q.Get("code_challenge")
		visit := func(state string) int {
			res, err := http.Get(q.Get("redirect_uri") + "/?code=abc&state=" + state)
			if err != nil {
				t.Error(err)
				return 0
			}
			res.Body.Close()
			return res.StatusCode
		}
		if visit("forged") != 404 {
			t.Error("an answer to a question nobody asked was accepted")
		}
		if visit(q.Get("state")) != 200 {
			t.Error("the browser was sent away")
		}
	})
	if err != nil || s.Name != "Beans" || s.UUID != "0123" || s.Token != "mc" || s.Refresh != "again" {
		t.Fatalf("got %+v, %v", s, err)
	}
	if s, err := Renew(t.Context(), "again"); err != nil || s.Token != "mc" {
		t.Fatalf("got %+v, %v", s, err)
	}
	for _, c := range [][2]string{{"child", "family"}, {"unapproved", "approved"}, {"not owned", "does not own"}} {
		problem = c[0]
		if _, err := Renew(t.Context(), "again"); err == nil || !strings.Contains(err.Error(), c[1]) {
			t.Errorf("%s: %v", c[0], err)
		} else if Down(err) {
			t.Errorf("%s counts as a problem of the service", c[0])
		}
	}
	for _, path := range []string{"/token", "/xbox", "/xsts", "/authentication/login_with_xbox", "/minecraft/profile"} {
		problem = "down " + path
		if _, err := Renew(t.Context(), "again"); !Down(err) {
			t.Errorf("%s: %v", problem, err)
		}
	}
	problem = "expired"
	if _, err := Renew(t.Context(), "again"); !errors.Is(err, ErrExpired) || Down(err) {
		t.Errorf("expired: %v", err)
	}
}
