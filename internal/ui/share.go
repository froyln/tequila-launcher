package ui

import (
	"context"
	"errors"

	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/mods"
)

// shareKey starts with a space, which no folder of an instance does.
const shareKey = " share"

// shareMods makes the same mods in different instances one file, or stops that
// if it is under way. The instances can be used in the meantime.
func (a *App) shareMods() {
	if j := a.jobs[shareKey]; j != nil {
		j.cancel()
		return
	}
	var ids []string
	for _, it := range a.library.items {
		if a.active(it.ID) == nil {
			ids = append(ids, it.ID)
		}
	}
	ctx, j := a.begin(shareKey, "")
	a.async(func() func() {
		defer j.cancel()
		var saved, total int64
		var problem error
		for _, id := range ids {
			total += mods.Shareable(a.dir, id)
		}
		j.Expect(total)
		for _, id := range ids {
			n, err := mods.Share(ctx, a.dir, id, &j.Job)
			saved += n
			if err != nil {
				problem = err
			}
			if ctx.Err() != nil {
				break
			}
		}
		return func() {
			delete(a.jobs, shareKey)
			a.prefs.measured = false
			switch {
			case errors.Is(problem, context.Canceled): // what is shared stays so
			case problem != nil:
				a.fail(lang.T("Not all mods could be read. %s", sentence(problem)))
			case saved == 0:
				a.say(lang.T("There is nothing more to share."))
			default:
				a.say(lang.T("Freed %s.", gigabytes(saved)))
			}
		}
	})
}
