package web

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// Parallel is how many files are worth downloading at once.
const Parallel = 12

// stall is how long a download may go without a single byte.
const stall = 30 * time.Second

// files is a client without a time limit, as a large file on a slow line takes
// long. Save gives up when nothing arrives instead.
var files = func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = Parallel
	return &http.Client{Transport: t, CheckRedirect: follow}
}()

// buffers are kept from one file to the next, as there are thousands.
var buffers = sync.Pool{New: func() any { return new([64 << 10]byte) }}

// Save downloads url to path. The file appears there only when it is complete
// and its SHA-1 matches, if one is given. Got is told about every part that
// arrives, and with a negative number when a failed attempt starts over.
func Save(ctx context.Context, url, path, sum string, got func(bytes int64)) error {
	return SaveWith(ctx, url, nil, path, sum, got)
}

// SaveWith is Save with extra request headers, such as an API key.
func SaveWith(ctx context.Context, url string, header map[string]string, path, sum string, got func(bytes int64)) error {
	for n := 1; ; n++ {
		size, again, err := save(ctx, url, header, path, sum, got)
		if err == nil {
			return nil
		}
		got(-size)
		if !again || n == attempts || ctx.Err() != nil {
			return err
		}
		select {
		case <-time.After(time.Duration(n) * time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func save(ctx context.Context, url string, header map[string]string, path, sum string, got func(int64)) (size int64, again bool, err error) {
	if isOffline(ctx) {
		return 0, false, errOffline
	}
	inner, cancel := context.WithCancel(ctx)
	defer cancel()
	watch := time.AfterFunc(stall, cancel)
	defer watch.Stop()

	req, err := http.NewRequestWithContext(inner, http.MethodGet, url, nil)
	if err != nil {
		return 0, false, err
	}
	host := req.URL.Host
	unreachable := func(err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if inner.Err() != nil {
			return fmt.Errorf(lang.T("%s stopped answering"), host)
		}
		return fmt.Errorf(lang.T("cannot reach %s. Check your connection: %w"), host, err)
	}
	req.Header.Set("User-Agent", UserAgent)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := files.Do(req)
	if err != nil {
		return 0, true, unreachable(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500, &StatusError{Host: host, Code: res.StatusCode}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, false, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".part-*")
	if err != nil {
		return 0, false, err
	}
	defer os.Remove(f.Name()) // no effect once renamed
	defer f.Close()
	hash := sha1.New()
	buf := buffers.Get().(*[64 << 10]byte)
	defer buffers.Put(buf)
	for {
		n, err := res.Body.Read(buf[:])
		if n > 0 {
			watch.Reset(stall)
			hash.Write(buf[:n])
			if _, err := f.Write(buf[:n]); err != nil {
				return size, false, err
			}
			size += int64(n)
			got(int64(n))
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return size, true, unreachable(err)
		}
	}
	if have := hex.EncodeToString(hash.Sum(nil)); sum != "" && !strings.EqualFold(have, sum) {
		return size, true, fmt.Errorf(lang.T("%s from %s arrived damaged"), filepath.Base(path), host)
	}
	// Without the Sync, a power cut could leave a file of the right size with
	// nothing in it. For all files of the game it takes less than a second.
	if err := errors.Join(f.Chmod(0o644), f.Sync(), f.Close()); err != nil {
		return size, false, err
	}
	return size, false, os.Rename(f.Name(), path)
}
