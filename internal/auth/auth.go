// Package auth signs in with Microsoft and gets the key that Minecraft needs to
// play online.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"

	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// ClientID is the launcher's registration with Microsoft, which Mojang has
// approved. It is public. A fork needs one of its own:
//
//	-ldflags "-X github.com/froyln/tequila-launcher/internal/auth.ClientID=..."
var ClientID = "96815f64-e4dd-4a5f-a945-dd3132a488cd"

// The services, in the order they are asked. Tests replace them.
var (
	loginURL     = "https://login.microsoftonline.com/consumers/oauth2/v2.0/"
	xboxURL      = "https://user.auth.xboxlive.com/user/authenticate"
	xstsURL      = "https://xsts.auth.xboxlive.com/xsts/authorize"
	minecraftURL = "https://api.minecraftservices.com/"
)

const scope = "XboxLive.signin offline_access"

// Account is a player who has signed in and owns the game.
type Account struct {
	Name string `json:"name"`
	UUID string `json:"uuid"`
}

// Session is what an account needs to play online. It is only kept in memory.
type Session struct {
	Account
	Token string
	// Refresh gets the next session, without asking the user. It is a secret for
	// the keychain.
	Refresh string
}

// ErrExpired means that the user has to sign in again.
var ErrExpired error = lang.Error("your sign-in has expired. Sign in again")

func secret() string {
	b := make([]byte, 32)
	rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// SignIn opens Microsoft's page in the user's browser and waits for the answer,
// which the browser brings to an address on this computer.
func SignIn(ctx context.Context, open func(url string)) (Session, error) {
	if ClientID == "" {
		return Session{}, errors.New(lang.T("this build of the launcher is not registered with Microsoft"))
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Session{}, err
	}
	back := fmt.Sprintf("http://localhost:%d", l.Addr().(*net.TCPAddr).Port)
	state, verifier := secret(), secret()
	type answer struct {
		code string
		err  error
	}
	got := make(chan answer, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/" || q.Get("state") != state {
			http.NotFound(w, r) // not from the page that was opened
			return
		}
		a, text := answer{code: q.Get("code")}, lang.T("Microsoft is done. Go back to Tequila, which now asks Minecraft about your account. You can close this page.")
		if a.code == "" {
			a.err = errors.New(lang.T("Microsoft did not sign you in"))
			if q.Get("error") == "access_denied" {
				a.err = context.Canceled
			}
			text = lang.T("You were not signed in. You can close this page and go back to Tequila.")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><title>Tequila</title><body style="font:20px sans-serif;background:#191320;color:#fff;display:grid;place-items:center;height:95vh">%s`, text)
		select {
		case got <- a:
		default:
		}
	})}
	go srv.Serve(l)
	defer func() { go srv.Shutdown(context.Background()) }() // lets the page finish

	sum := sha256.Sum256([]byte(verifier))
	open(loginURL + "authorize?" + url.Values{
		"client_id": {ClientID}, "response_type": {"code"}, "redirect_uri": {back}, "scope": {scope}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		"prompt": {"select_account"},
	}.Encode())
	select {
	case <-ctx.Done():
		return Session{}, ctx.Err()
	case a := <-got:
		if a.err != nil {
			return Session{}, a.err
		}
		return finish(ctx, url.Values{
			"client_id": {ClientID}, "grant_type": {"authorization_code"}, "code": {a.code},
			"redirect_uri": {back}, "code_verifier": {verifier}, "scope": {scope},
		})
	}
}

// Renew gets a new session with the secret from the last one.
func Renew(ctx context.Context, refresh string) (Session, error) {
	return finish(ctx, url.Values{
		"client_id": {ClientID}, "grant_type": {"refresh_token"}, "refresh_token": {refresh}, "scope": {scope},
	})
}

// finish goes from Microsoft through Xbox to Minecraft.
func finish(ctx context.Context, form url.Values) (Session, error) {
	var s Session
	data, status, err := web.Post(ctx, loginURL+"token", "application/x-www-form-urlencoded", []byte(form.Encode()))
	if err != nil {
		return s, err
	}
	var ms struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Error   string `json:"error"`
	}
	_ = json.Unmarshal(data, &ms) // an empty answer is handled below
	if ms.Error == "invalid_grant" {
		return s, ErrExpired
	}
	if overloaded(status) {
		return s, refused("Microsoft", status, nil)
	}
	if status != http.StatusOK || ms.Access == "" {
		return s, fmt.Errorf(lang.T("Microsoft refused the sign-in (error %d %s)"), status, ms.Error)
	}
	s.Refresh = ms.Refresh

	type token struct {
		Token  string `json:"Token"`
		XErr   int64  `json:"XErr"`
		Claims struct {
			Users []struct {
				Hash string `json:"uhs"`
			} `json:"xui"`
		} `json:"DisplayClaims"`
	}
	var xbox, xsts token
	if status, err := postJSON(ctx, xboxURL, map[string]any{
		"Properties":   map[string]any{"AuthMethod": "RPS", "SiteName": "user.auth.xboxlive.com", "RpsTicket": "d=" + ms.Access},
		"RelyingParty": "http://auth.xboxlive.com", "TokenType": "JWT",
	}, &xbox); err != nil || status != http.StatusOK {
		return s, refused("Xbox", status, err)
	}
	status, err = postJSON(ctx, xstsURL, map[string]any{
		"Properties":   map[string]any{"SandboxId": "RETAIL", "UserTokens": []string{xbox.Token}},
		"RelyingParty": "rp://api.minecraftservices.com/", "TokenType": "JWT",
	}, &xsts)
	if text := xboxProblem(xsts.XErr); err == nil && text != "" {
		return s, errors.New(text)
	}
	if err != nil || status != http.StatusOK || len(xsts.Claims.Users) == 0 {
		return s, refused("Xbox", status, err)
	}
	var mc struct {
		Token string `json:"access_token"`
	}
	status, err = postJSON(ctx, minecraftURL+"authentication/login_with_xbox", map[string]any{
		"identityToken": "XBL3.0 x=" + xsts.Claims.Users[0].Hash + ";" + xsts.Token,
	}, &mc)
	if status == http.StatusForbidden {
		return s, errors.New(lang.T("Mojang has not approved this launcher for signing in yet"))
	}
	if err != nil || status != http.StatusOK || mc.Token == "" {
		return s, refused("Minecraft", status, err)
	}
	s.Token = mc.Token

	var profile struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	err = web.JSONWith(ctx, minecraftURL+"minecraft/profile", http.Header{"Authorization": {"Bearer " + mc.Token}}, &profile)
	var se *web.StatusError
	if errors.As(err, &se) && se.Code == http.StatusNotFound || err == nil && profile.ID == "" {
		return s, errors.New(lang.T("this Microsoft account does not own Minecraft: Java Edition, or has not chosen a player name yet"))
	}
	if err != nil {
		return s, err
	}
	s.Name, s.UUID = profile.Name, profile.ID
	return s, nil
}

func postJSON(ctx context.Context, url string, body, v any) (status int, err error) {
	data, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}
	data, status, err = web.Post(ctx, url, "application/json", data)
	if err != nil {
		return status, err
	}
	if err := json.Unmarshal(data, v); err != nil && status == http.StatusOK {
		return status, fmt.Errorf(lang.T("unexpected response from the server: %w"), err)
	}
	return status, nil
}

func refused(who string, status int, err error) error {
	if err != nil {
		return err
	}
	if overloaded(status) {
		return &web.StatusError{Host: who, Code: status}
	}
	return fmt.Errorf(lang.T("%s refused the sign-in (error %d). Try again later"), who, status)
}

// overloaded reports whether a status is about the service, not the account.
func overloaded(status int) bool { return status >= 500 || status == http.StatusTooManyRequests }

// Down reports whether signing in failed because a service cannot be reached or
// has problems of its own, which tells nothing about the account.
func Down(err error) bool {
	var unreachable *url.Error
	var status *web.StatusError
	return errors.As(err, &unreachable) || errors.As(err, &status) && overloaded(status.Code)
}

// xboxProblem explains the numbers that Xbox gives instead of reasons.
func xboxProblem(code int64) string {
	switch code {
	case 0:
		return ""
	case 2148916233:
		return lang.T("this Microsoft account has no Xbox profile yet. Sign in once at minecraft.net to make one")
	case 2148916235:
		return lang.T("Xbox is not available in your country, so Microsoft does not let this account play")
	case 2148916236, 2148916237:
		return lang.T("Microsoft wants to check your age first. Sign in at xbox.com to do that")
	case 2148916238:
		return lang.T("this account belongs to a child, and an adult has to add it to a Microsoft family first")
	}
	return lang.T("Xbox does not let this account play (error %d)", code)
}
