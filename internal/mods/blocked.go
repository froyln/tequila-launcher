package mods

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/core"
	"github.com/froyln/tequila-launcher/internal/lang"
)

// Finder looks for files that the player has downloaded with a browser. It only
// reads, and knows a file by its size and SHA-1, as browsers change names.
type Finder struct {
	Folder string
	hashes map[string]hashed // by name
}

type hashed struct {
	size int64
	at   time.Time
	sum  string
}

// Find returns where files are that are wanted, by their SHA-1. Those that are
// not there yet are left out.
func (f *Finder) Find(ctx context.Context, wanted []Missing) (map[string]string, error) {
	entries, err := os.ReadDir(f.Folder)
	if err != nil {
		return nil, fmt.Errorf(lang.T("the folder for downloads cannot be read: %w"), err)
	}
	if f.hashes == nil {
		f.hashes = map[string]hashed{}
	}
	found := map[string]string{}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil || !slices.ContainsFunc(wanted, func(m Missing) bool { return m.Findable() && m.Size == info.Size() }) {
			continue
		}
		at := filepath.Join(f.Folder, e.Name())
		h, ok := f.hashes[at]
		if !ok || h.size != info.Size() || !h.at.Equal(info.ModTime()) {
			sum, err := core.HashFile(ctx, at)
			if ctx.Err() != nil {
				return found, ctx.Err()
			}
			if err != nil {
				continue // the browser may still have it
			}
			h = hashed{info.Size(), info.ModTime(), sum}
			f.hashes[at] = h
		}
		if slices.ContainsFunc(wanted, func(m Missing) bool { return strings.EqualFold(m.SHA1, h.sum) }) {
			found[h.sum] = at
		}
	}
	return found, nil
}

// Findable reports whether enough is known about the file to tell it from
// others.
func (m Missing) Findable() bool { return len(m.SHA1) == 40 && m.Size > 0 }

// FillIn puts files that an instance made from a modpack lacks where they
// belong, if another instance or the folder for downloads has them. It returns
// those that are still missing.
func FillIn(ctx context.Context, d core.Dir, id string, f *Finder) ([]Missing, error) {
	defer claim(d, id)()
	list := StillMissing(d, id)
	put := func(m Missing, get func(to string) error) error {
		if !allowed(m.Path) {
			return errPack
		}
		to := filepath.Join(d.GameDir(id), filepath.FromSlash(m.Path))
		if m.Off {
			to += disabled
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		tmp, err := os.MkdirTemp(d.InstanceDir(id), incomingName)
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		if err := get(filepath.Join(tmp, "file")); err != nil {
			return err
		}
		return os.Rename(filepath.Join(tmp, "file"), to)
	}
	var added []Missing
	take := func(get func(m Missing, to string) error) (err error) {
		list = slices.DeleteFunc(list, func(m Missing) bool {
			if err != nil || !m.Findable() {
				return false
			}
			switch failed := put(m, func(to string) error { return get(m, to) }); {
			case errors.Is(failed, errNotThere):
				return false
			case failed != nil:
				err = fmt.Errorf(lang.T("%s cannot be put into the instance: %w"), m.Title, failed)
				return false
			}
			added = append(added, m)
			return true
		})
		return err
	}
	err := take(func(m Missing, to string) error {
		if !installable(m.Path) || !d.Take(ctx, m.SHA1, to) {
			return errNotThere
		}
		return nil
	})
	if err == nil && len(list) > 0 {
		var found map[string]string
		if found, err = f.Find(ctx, list); err == nil {
			err = take(func(m Missing, to string) error {
				from := found[strings.ToLower(m.SHA1)]
				if from == "" {
					return errNotThere
				}
				return copyIn(ctx, d, from, to, m.SHA1, installable(m.Path))
			})
		}
	}
	return list, errors.Join(err, note(d, id, added))
}

var errNotThere error = lang.Error("it is not there")

// note writes down which files came with the modpack after all.
func note(d core.Dir, id string, added []Missing) error {
	if len(added) == 0 {
		return nil
	}
	items, err := List(d, id)
	if err != nil {
		return err
	}
	for i, it := range items {
		for _, m := range added {
			if it.Kind != content.DataPack && it.folder()+"/"+it.File == m.Path {
				items[i].Pack, items[i].Title, items[i].Page = true, m.Title, m.Page
			}
		}
	}
	return save(d, id, items)
}

// copyIn copies a file of the player's and makes sure that it is the right one.
func copyIn(ctx context.Context, d core.Dir, from, to, sum string, share bool) error {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r) // both are files, so the system can share their data
	if err := errors.Join(err, w.Close()); err != nil {
		return err
	}
	if have, err := core.HashFile(ctx, to); err != nil {
		return err
	} else if !strings.EqualFold(have, sum) {
		return fmt.Errorf(lang.T("%s has changed meanwhile"), filepath.Base(from))
	}
	if share {
		_, _ = d.Share(ctx, to, sum) // only saves space
	}
	return nil
}

// WebOnly means that the authors only allow downloads from the web page. A
// Finder can look for the files, and Job.Local tells where they are.
type WebOnly struct {
	Site  string
	Files []Missing
}

func (e *WebOnly) Error() string {
	var names []string
	for _, m := range e.Files {
		names = append(names, m.Title)
	}
	return lang.T("the web page on %s is the only place to download %s", e.Site, strings.Join(names, ", "))
}

// webOnly describes a version without an address.
func webOnly(site string, p content.Project, v content.Version) Missing {
	m := Missing{Title: cmp.Or(p.Title, path.Base(v.File.Name)), Page: p.Page, SHA1: v.File.SHA1, Size: v.File.Size}
	if site == "CurseForge" && p.Page != "" && v.ID != "" {
		m.Page += "/files/" + v.ID
	}
	return m
}
