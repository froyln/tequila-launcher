package mods

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/froyln/tequila-launcher/internal/content"
)

// bulkSite tells about many files at once, and counts the questions about one.
type bulkSite struct {
	site
	down  bool
	asked chan string
}

func (s bulkSite) Newest(_ context.Context, hashes []string, _ string, _ []string) (map[string]content.Found, error) {
	if s.down {
		return nil, errors.New("down")
	}
	found := map[string]content.Found{}
	for id, list := range s.all {
		for _, v := range list {
			if slices.Contains(hashes, v.File.SHA1) {
				found[v.File.SHA1] = content.Found{Project: content.Project{ID: id}, Version: list[0]}
			}
		}
	}
	return found, nil
}

func (s bulkSite) Versions(ctx context.Context, id, game, loader string) ([]content.Version, error) {
	select {
	case s.asked <- id:
	default:
	}
	return s.site.Versions(ctx, id, game, loader)
}

// TestBulk asks only for the versions of what may have an update.
func TestBulk(t *testing.T) {
	d, in, small := setup(t)
	var j Job
	if _, err := Install(t.Context(), d, small, in, want("iris"), &j); err != nil {
		t.Fatal(err)
	}
	list, err := List(d, in.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, down := range []bool{false, true} {
		s := bulkSite{small, down, make(chan string, 9)}
		found, err := Updates(t.Context(), d, []content.Source{s}, in, list)
		if err != nil || len(found["Test"]) != 1 || found["Test"][0].Version.ID != "sodium-2" {
			t.Errorf("updates %+v, %v", found, err)
		}
		// Those that are not known to be the newest are asked for one by one, for
		// Quilt and then for Fabric.
		if n := len(s.asked); down && n != 6 || !down && n != 2 {
			t.Errorf("asked %d times while down is %v", n, down)
		}
	}
}
