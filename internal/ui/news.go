package ui

import (
	"context"
	"strings"

	"github.com/froyln/tequila-launcher/internal/content"
	"github.com/froyln/tequila-launcher/internal/lang"
	"github.com/froyln/tequila-launcher/internal/web"
)

const (
	latestURL  = "https://api.github.com/repos/froyln/tequila-launcher/releases/latest"
	latestPage = "https://github.com/froyln/tequila-launcher/releases/latest"
)

// latest is the number of the launcher's newest version, or empty if that is
// not known.
func latest(ctx context.Context) string {
	var release struct {
		Tag string `json:"tag_name"`
	}
	if web.JSON(ctx, latestURL, &release) != nil {
		return "" // it is asked again at the next start
	}
	if v := strings.TrimPrefix(release.Tag, "v"); content.IsRelease(v) {
		return v
	}
	return ""
}

// lookForNews finds out whether there is a newer version of the launcher. Each
// is told about once, and Settings goes on showing it.
func (a *App) lookForNews() {
	if a.settings.Quiet || a.latest == nil {
		return
	}
	a.async(func() func() {
		v := a.latest(context.Background())
		return func() {
			if v == "" || content.CompareGames(v, web.Version) <= 0 {
				return
			}
			a.news = v
			if a.settings.Told != v && a.toast.text == "" {
				a.settings.Told = v
				a.saveSettings()
				a.say(lang.T("Tequila %s is out. You can get it from Settings, under Files.", v))
			}
		}
	})
}
