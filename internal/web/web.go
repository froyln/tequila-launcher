// Package web is the launcher's only route to the network. It fetches JSON and
// small files with a shared connection pool, size limits and retries.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// Version is that of the launcher. The packages are named after it too.
const Version = "1.2.1"

// UserAgent identifies the launcher. Modrinth rejects generic ones.
const UserAgent = "tequila-launcher/" + Version

const (
	attempts = 3
	maxWait  = 10 * time.Second
	maxJSON  = 32 << 20
)

var client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: follow}

// follow decides about a server that sends us elsewhere. Headers such as an API
// key are only for the site that they were meant for, and Go passes on those
// that it does not know. A file must not come unprotected in the end either.
func follow(req *http.Request, via []*http.Request) error {
	first := via[0]
	if len(via) >= 10 {
		return errors.New(lang.T("it leads in circles"))
	}
	if first.URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New(lang.T("it leads to an address without encryption"))
	}
	if site(req.URL) != site(first.URL) {
		if req.Body != nil { // what was asked may be a secret too, such as when signing in
			return errors.New(lang.T("it leads to another site"))
		}
		for name := range req.Header {
			if !slices.Contains([]string{"User-Agent", "Accept", "Content-Type", "Referer"}, name) {
				delete(req.Header, name)
			}
		}
	}
	return nil
}

// site is what all servers of one owner have in common, such as forgecdn.net
// for those with the files of CurseForge, which send us to each other.
func site(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if _, err := netip.ParseAddr(host); err == nil {
		return u.Host
	}
	parts := strings.Split(host, ".")
	return strings.Join(parts[max(len(parts)-2, 0):], ".")
}

type offline struct{}

// Offline returns a context in which nothing is asked of any server. What
// would need one fails at once.
func Offline(ctx context.Context) context.Context { return context.WithValue(ctx, offline{}, true) }

var errOffline = errors.New("not asked, as only what is here is wanted")

func isOffline(ctx context.Context) bool { return ctx.Value(offline{}) != nil }

// StatusError is a response other than 200 OK.
type StatusError struct {
	Host string
	Code int
}

func (e *StatusError) Error() string {
	switch {
	case e.Code == http.StatusTooManyRequests:
		return lang.T("%s is receiving too many requests. Try again in a minute.", e.Host)
	case e.Code >= 500:
		return lang.T("%s is having problems (error %d). Try again later.", e.Host, e.Code)
	}
	return lang.T("%s refused the request (error %d).", e.Host, e.Code)
}

// JSON fetches url and decodes the response into v.
func JSON(ctx context.Context, url string, v any) error { return JSONWith(ctx, url, nil, v) }

// JSONWith is JSON with extra request headers, such as an API key.
func JSONWith(ctx context.Context, url string, header http.Header, v any) error {
	data, err := fetch(ctx, url, header, maxJSON)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf(lang.T("unexpected response from the server: %w"), err)
	}
	return nil
}

// Get fetches url into memory, failing if the body is larger than limit bytes.
// Network failures, rate limits and server errors are retried.
func Get(ctx context.Context, url string, limit int64) ([]byte, error) {
	return fetch(ctx, url, nil, limit)
}

func fetch(ctx context.Context, url string, header http.Header, limit int64) ([]byte, error) {
	for n := 1; ; n++ {
		data, wait, err := get(ctx, url, header, limit)
		if err == nil || wait < 0 || n == attempts || ctx.Err() != nil {
			return data, err
		}
		if wait == 0 {
			wait = time.Duration(n) * 500 * time.Millisecond
		}
		if wait > maxWait {
			return nil, err // better to tell the user than to appear stuck
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// get makes one attempt. A negative wait means retrying cannot help, and zero
// means the server did not say how long to wait.
func get(ctx context.Context, url string, header http.Header, limit int64) (data []byte, wait time.Duration, err error) {
	if isOffline(ctx) {
		return nil, -1, errOffline
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, -1, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", UserAgent)
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, -1, ctx.Err()
		}
		return nil, 0, fmt.Errorf(lang.T("cannot reach %s. Check your connection: %w"), req.URL.Host, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		err := &StatusError{Host: req.URL.Host, Code: res.StatusCode}
		if res.StatusCode != http.StatusTooManyRequests && res.StatusCode < 500 {
			return nil, -1, err
		}
		for _, h := range []string{"Retry-After", "X-Ratelimit-Reset"} {
			if s, e := strconv.Atoi(res.Header.Get(h)); e == nil && s > 0 {
				return nil, time.Duration(s) * time.Second, err
			}
		}
		return nil, 0, err
	}
	data, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, 0, err
	}
	if int64(len(data)) > limit {
		return nil, -1, errors.New(lang.T("the response from %s is too large", req.URL.Host))
	}
	return data, 0, nil
}

// Post sends data and returns the answer with its status, whatever that is, as
// sign-in services explain in the answer what is wrong. It is never repeated.
func Post(ctx context.Context, url, kind string, body []byte) (data []byte, status int, err error) {
	return send(ctx, http.MethodPost, url, nil, kind, body, 1<<20)
}

// Send is Post with a choice of method and extra request headers.
func Send(ctx context.Context, method, url string, header http.Header, kind string, body []byte) (data []byte, status int, err error) {
	return send(ctx, method, url, header, kind, body, 1<<20)
}

// Ask sends a question as JSON and decodes the answer into v.
func Ask(ctx context.Context, url string, header http.Header, question, v any) error {
	body, err := json.Marshal(question)
	if err != nil {
		return err
	}
	data, status, err := send(ctx, http.MethodPost, url, header, "application/json", body, maxJSON)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		host := url
		if req, err := http.NewRequest(http.MethodPost, url, nil); err == nil {
			host = req.URL.Host
		}
		return &StatusError{Host: host, Code: status}
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf(lang.T("unexpected response from the server: %w"), err)
	}
	return nil
}

func send(ctx context.Context, method, url string, header http.Header, kind string, body []byte, limit int64) (data []byte, status int, err error) {
	if isOffline(ctx) {
		return nil, 0, errOffline
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Content-Type", kind)
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, 0, fmt.Errorf(lang.T("cannot reach %s. Check your connection: %w"), req.URL.Host, err)
	}
	defer res.Body.Close()
	data, err = io.ReadAll(io.LimitReader(res.Body, limit))
	return data, res.StatusCode, err
}
