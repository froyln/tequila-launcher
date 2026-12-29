package launch

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
	"sync/atomic"

	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

// repairing marks a context in which files are read to see whether they are
// whole, and mod loaders are installed again.
type repairing struct{}

func repairs(ctx context.Context) bool { return ctx.Value(repairing{}) != nil }

// mending is set while files that look complete may be taken away.
var mending atomic.Bool

// Repair compares all files that an instance shares with others to their
// hashes, and gets the damaged ones again. The instance's own files stay as
// they are. No game may be running, as it could be reading them.
func Repair(ctx context.Context, d core.Dir, in core.Instance, p *Progress) error {
	mending.Store(true)
	defer mending.Store(false)
	_, err := Prepare(context.WithValue(ctx, repairing{}, true), d, in, p)
	return err
}

// discard removes files that are not what they should be.
func discard(ctx context.Context, p *Progress, files []file) error {
	var total int64
	for _, f := range files {
		total += f.size
	}
	p.Begin(lang.T("Checking files"), total)
	for _, f := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p.Add(f.size)
		if f.url == "" || !f.there() { // without an address an installer makes it
			continue
		}
		sum, err := f.sum(ctx)
		if err != nil {
			return err
		}
		if sum == "" {
			continue // nobody knows what it should be
		}
		have, err := hashFile(f.path)
		if err == nil && strings.EqualFold(have, sum) {
			continue
		}
		if err := os.Remove(f.path); err != nil {
			return err
		}
	}
	return nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// sum returns the SHA-1 that a file should have. If the list it comes from does
// not tell, the server is asked, as Maven repositories keep it beside each
// file. It is empty if that is not so.
func (f file) sum(ctx context.Context) (string, error) {
	if f.sha1 != "" {
		return f.sha1, nil
	}
	data, err := web.Get(ctx, f.url+".sha1", 4<<10)
	var status *web.StatusError
	if errors.As(err, &status) && status.Code < 500 && status.Code != 429 {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	word, _, _ := strings.Cut(strings.TrimSpace(string(data)), " ") // some add the file's name
	if raw, err := hex.DecodeString(word); err != nil || len(raw) != sha1.Size {
		return "", nil
	}
	return word, nil
}
