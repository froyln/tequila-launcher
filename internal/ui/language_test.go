package ui

import (
	"image"
	"os"
	"testing"
	"time"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// TestLanguage switches the language in the settings, as a person would.
func TestLanguage(t *testing.T) {
	defer lang.Use("en")
	s := newScreen(t, 1)
	s.click("Settings")
	s.click("Language: Same as the system")
	s.click("Español")
	if s.waitFor("Spanish", func() bool { return s.has("Ajustes") && s.has("Apariencia") }); s.app.settings.Language != "es" {
		t.Errorf("the language is %q", s.app.settings.Language)
	}
	if kept, err := s.app.dir.LoadSettings(); err != nil || kept.Language != "es" {
		t.Error("the language was not saved", err)
	}
	s.click("Instancias")
	s.click("Crear una instancia")
	s.click("Cargador de mods: Ninguno")
	s.click("Fabric")
	s.click("Cancelar")
	s.click("Salir") // as the loader was changed
	s.click("Ajustes")
	s.click("Idioma: Español")
	s.click("English")
	s.waitFor("English", func() bool { return s.has("Settings") })
}

// TestSnapshotLanguages saves the pages with much text in all languages.
func TestSnapshotLanguages(t *testing.T) {
	out := os.Getenv("TEQUILA_SNAPSHOT")
	if out == "" {
		t.Skip("set TEQUILA_SNAPSHOT to a folder to save screenshots")
	}
	for _, l := range lang.Languages[1:] {
		t.Run(l[0], func(t *testing.T) { snapshotLanguage(t, out, l[0]) })
	}
}

func snapshotLanguage(t *testing.T, out, code string) {
	defer lang.Use("en")
	s := newScreen(t, 1)
	lang.Use(code)
	s.size = image.Pt(960, 620) // where the room is least
	a := s.app
	save := func(name string) {
		s.waitFor("pictures", func() bool {
			return (a.slide.at == 0 || a.slide.at == 100) && !time.Now().Before(a.library.openAt) && a.worlds.loading == 0 && a.web.loading == 0 && a.local.loading == 0 && time.Since(a.backdrop.changed) > blend+100*time.Millisecond
		})
		s.save(out, "l-"+code+"-"+name)
	}
	save("empty")
	s.seven()
	a.library.reload(a)
	s.waitFor("instances", func() bool { return len(a.library.items) == 7 })
	s.click("Skyblock")
	save("library")
	it := a.library.current()
	openForm(a, &it.Instance)
	s.waitFor("versions", func() bool { return len(a.form.shown) > 0 })
	save("form")
	a.form.part.clicks[1].Click()
	s.frame()
	save("tuning")
	a.openSaves(it)
	s.waitFor("worlds", func() bool { return a.saves.loaded })
	save("worlds")
	a.openContents(it)
	save("mods")
	a.openExport(it)
	s.waitFor("parts", func() bool { return a.exports.loaded })
	save("export")
	a.openImport()
	save("import")
	a.goTo(pageTrash)
	save("trash")
	a.goTo(pageSkins)
	save("skins")
	a.goTo(pageShots)
	save("shots")
	a.goTo(pageDiscover)
	s.waitFor("results", func() bool {
		return !a.discover.loading && len(a.discover.hits) > 0 && len(a.discover.groups[a.discover.shelf(a)]) > 0
	})
	save("discover")
	a.discover.hits[0].click.Click()
	s.frame()
	s.waitFor("project versions", func() bool { return a.discover.project != nil && !a.discover.versionsBusy })
	save("details")
	a.goTo(pageSettings)
	s.frame()
	for i, name := range sectionNames {
		a.prefs.section.clicks[i].Click()
		s.frame()
		save("settings-" + name)
	}
}
