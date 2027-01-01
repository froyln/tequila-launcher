package core

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Store keeps one copy of each mod or pack for all instances, named by its
// SHA-1. The files in the instances are further names of the same file (hard
// links), so they need no space, and one that has no other name is not used any
// more. All of them are read-only, as a change would reach every instance.
func (d Dir) Store() string { return filepath.Join(string(d), "store") }

func (d Dir) stored(sum string) (string, error) {
	sum = strings.ToLower(sum)
	if b, err := hex.DecodeString(sum); err != nil || len(b) != sha1.Size {
		return "", fmt.Errorf("%q is not a SHA-1", sum)
	}
	return filepath.Join(d.Store(), sum[:2], sum), nil
}

// buffers are kept for HashFile, which is called for hundreds of files in a row.
var buffers = sync.Pool{New: func() any { return new([256 << 10]byte) }}

// HashFile returns the SHA-1 of a file.
func HashFile(ctx context.Context, name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash, buf := sha1.New(), buffers.Get().(*[256 << 10]byte)
	defer buffers.Put(buf)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf[:])
		hash.Write(buf[:n])
		if errors.Is(err, io.EOF) {
			return hex.EncodeToString(hash.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}

// Take puts a file of the store at a path where nothing is yet, and reports
// whether it could.
func (d Dir) Take(ctx context.Context, sum, to string) bool {
	from, err := d.stored(sum)
	if err != nil {
		return false
	}
	have, err := HashFile(ctx, from)
	if err != nil {
		return false
	}
	if !strings.EqualFold(have, sum) { // somebody has changed it after all
		os.Remove(from)
		return false
	}
	_ = os.Chmod(from, 0o444) // on Windows, removing one name makes all writable
	return os.MkdirAll(filepath.Dir(to), 0o755) == nil && os.Link(from, to) == nil
}

// Share makes a file, whose SHA-1 is known, one with the same file of other
// instances. It returns how much space that saves. Where the disk cannot do it,
// the file stays as it is.
func (d Dir) Share(ctx context.Context, name, sum string) (saved int64, err error) {
	at, err := d.stored(sum)
	if err != nil {
		return 0, err
	}
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return 0, err
	}
	if there, err := os.Lstat(at); err == nil && os.SameFile(info, there) {
		return 0, nil
	}
	// A new name first, then in place of the file, which is never missing.
	tmp := filepath.Join(filepath.Dir(name), ".tmp-"+sum)
	os.Remove(tmp) // of an interruption
	if d.Take(ctx, sum, tmp) {
		if err := replace(tmp, name); err != nil {
			os.Remove(tmp)
			return 0, err
		}
		return info.Size(), nil
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return 0, err
	}
	if os.Link(name, at) == nil {
		return 0, os.Chmod(at, 0o444)
	}
	return 0, nil
}

// Collect deletes the files of the store that no instance uses. It returns how
// much space the others save.
func (d Dir) Collect() (saved int64) {
	_ = filepath.WalkDir(d.Store(), func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return nil // it is not there, or cannot be read
		}
		switch n, size := links(path); {
		case n == 1:
			os.Remove(path)
		case n > 2:
			saved += int64(n-2) * size
		}
		return nil
	})
	return saved
}
