package mods

import (
	"context"
	"os"
	"path/filepath"

	"github.com/froyln/tequila-launcher/internal/core"
)

// Share makes the mods and packs of an instance one with the same files of
// other instances, and returns how much space that saves. What cannot be shared,
// such as a file that is in use on Windows, stays as it is.
func Share(ctx context.Context, d core.Dir, id string, j *Job) (saved int64, err error) {
	defer claim(d, id)()
	game := d.GameDir(id)
	for _, f := range folders {
		if _, err := os.Lstat(filepath.Join(game, f[0])); err != nil {
			continue // data packs are in worlds, and rarely large
		}
		err := walk(game, f[0], func(name string, info os.FileInfo) error {
			if !installable(name) {
				return nil
			}
			at := filepath.Join(game, filepath.FromSlash(name))
			sum, err := core.HashFile(ctx, at)
			if err == nil {
				var n int64
				n, _ = d.Share(ctx, at, sum)
				saved += n
			}
			j.Add(info.Size())
			return ctx.Err()
		})
		if err != nil {
			return saved, err
		}
	}
	return saved, nil
}

// Shareable is how many bytes Share would look through.
func Shareable(d core.Dir, id string) (bytes int64) {
	for _, f := range folders {
		bytes += core.Size(filepath.Join(d.GameDir(id), f[0]))
	}
	return bytes
}
