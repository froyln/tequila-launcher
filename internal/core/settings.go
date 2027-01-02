package core

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/froyln/tequila-launcher/internal/lang"
)

const damagedName = "settings-damaged.json"

// Memory limits for an instance, in MiB.
const (
	MinMemory = 1024
	MaxMemory = 32768
)

// Account is a player who has signed in.
type Account struct {
	Name string `json:"name"`
	ID   string `json:"id"` // the UUID
}

// Layout is where things are, which a theme can change.
type Layout struct {
	Design string `json:"design"`
	Tabs   string `json:"tabs"`
	Tiles  string `json:"tiles"`
	Panel  string `json:"panel"`
}

// Settings are the user's launcher-wide preferences. Unknown values behave
// like the default ones.
type Settings struct {
	// Collapsed holds the names of instance groups shown closed.
	Collapsed []string `json:"collapsed"`
	// Groups are the instance groups in the user's order, and Order the IDs of
	// the instances in it. Either can lack some that exist.
	Groups []string `json:"groups,omitempty"`
	Order  []string `json:"order,omitempty"`
	// GroupLayout puts small groups "beside" each other, or each one "below" the
	// last.
	GroupLayout string `json:"groupLayout"`
	// Selected is the instance shown when the launcher opens.
	Selected string `json:"selected"`

	// Design is the look of everything: "worlds" or "minimal".
	Design string `json:"design"`
	// Language is a code such as "es", or empty for that of the system.
	Language string `json:"language,omitempty"`
	// Tabs is where the main navigation goes: "top", "left" or "right".
	Tabs string `json:"tabs"`
	// Tiles is the size of instances in the grid: "tiny", "small",
	// "medium", "large" or "huge".
	Tiles string `json:"tiles"`
	// Sort is the order of instances: "name", "played", "time", "new",
	// "version" or "own", which is Order.
	Sort string `json:"sort"`
	// ShotSort is the order of screenshots: "instance", "new" or "old".
	ShotSort string `json:"shotSort"`
	// Scale is the size of the interface in percent.
	Scale int `json:"scale"`
	// Accent is the colour of buttons and selections.
	Accent string `json:"accent"`
	// Shade is the colour of the background and the surfaces on it.
	Shade string `json:"shade,omitempty"`
	// Theme is the ID of the theme in use, or empty for the launcher's own look,
	// and BeforeTheme is the layout from before it, which comes back with that.
	Theme       string  `json:"theme,omitempty"`
	BeforeTheme *Layout `json:"beforeTheme,omitempty"`
	// Plain replaces the blurred picture behind the pages with one colour.
	Plain bool `json:"plain"`
	// Calm turns animations off.
	Calm bool `json:"calm"`

	// Panel is where an instance's details go: "right", "left" or "hidden".
	Panel string `json:"panel"`
	// PanelWidth is "narrow", "medium" or "wide".
	PanelWidth string `json:"panelWidth"`
	// PanelPicture is what the panel shows: the instance's "world", its newest
	// screenshot ("shot"), or the user's "own" picture, which is Picture.
	PanelPicture string `json:"panelPicture"`
	// Picture is a file in the pictures folder.
	Picture string `json:"picture"`
	// PanelHide lists parts of the panel that are left out.
	PanelHide []string `json:"panelHide"`
	// Frozen shows only the first picture of a GIF.
	Frozen bool `json:"frozen"`

	// Skin and Cape are the file names of those in use, and RecentSkins of
	// those used before, newest first.
	Skin        string   `json:"skin"`
	Cape        string   `json:"cape"`
	RecentSkins []string `json:"recentSkins"`
	// SkinSlim is the body that the skin in use was put on with, or nil for that
	// of its picture. SlimSkins holds what the user chose for their skins.
	SkinSlim  *bool           `json:"skinSlim,omitempty"`
	SlimSkins map[string]bool `json:"slimSkins,omitempty"` // by file name
	// Player is the name whose skins and capes were looked up last.
	Player string `json:"player"`

	// Account and AccountID are the name and the UUID of the active player, one
	// of Accounts, who have all signed in. The secret that belongs to each is in
	// the system's keychain.
	Account   string    `json:"account,omitempty"`
	AccountID string    `json:"accountID,omitempty"`
	Accounts  []Account `json:"accounts,omitempty"`

	// Downloads is where the browser puts files, or empty for the usual place.
	Downloads string `json:"downloads,omitempty"`

	// Source is the site that Discover opens with.
	Source string `json:"source"`
	// CurseForgeKey is the user's own API key.
	CurseForgeKey string `json:"curseForgeKey"`

	// Quiet is for not looking for new versions of the launcher, and Told is the
	// last one that the user heard of.
	Quiet bool   `json:"quiet,omitempty"`
	Told  string `json:"told,omitempty"`
	// AutoUpdate installs new versions of the launcher without a question.
	AutoUpdate bool `json:"autoUpdate,omitempty"`

	// OpenLog opens the log of a game when it starts.
	OpenLog bool `json:"openLog,omitempty"`
	// CloseOnPlay closes the launcher soon after a game starts.
	CloseOnPlay bool `json:"closeOnPlay,omitempty"`

	// Snapshots includes snapshots when choosing a Minecraft version.
	Snapshots bool `json:"snapshots"`
	// MemoryMB and Loader are given to newly created instances.
	MemoryMB int    `json:"memoryMB"`
	Loader   Loader `json:"loader"`
}

const maxRecent = 12

// UseSkin makes a skin the one in use and remembers it.
func (s *Settings) UseSkin(file string) {
	recent := []string{file}
	for _, f := range s.RecentSkins {
		if f != file && len(recent) < maxRecent {
			recent = append(recent, f)
		}
	}
	s.Skin, s.RecentSkins = file, recent
}

// HasAccount reports whether a player is signed in.
func (s *Settings) HasAccount(id string) bool {
	return slices.ContainsFunc(s.Accounts, func(a Account) bool { return a.ID == id })
}

// AddAccount adds a player, or updates their name, and makes them active.
func (s *Settings) AddAccount(name, id string) {
	if !s.HasAccount(id) {
		s.Accounts = append(s.Accounts, Account{name, id})
	}
	s.Account, s.AccountID = name, id
	s.RenameAccount(name, id)
}

// RenameAccount notes the name that a player goes by now, and reports whether
// that changed anything.
func (s *Settings) RenameAccount(name, id string) (changed bool) {
	for i := range s.Accounts {
		if s.Accounts[i].ID == id && s.Accounts[i].Name != name {
			s.Accounts[i].Name, changed = name, true
		}
	}
	if s.AccountID == id && s.Account != name {
		s.Account, changed = name, true
	}
	return changed
}

// RemoveAccount forgets a player. If they were active, the next one is.
func (s *Settings) RemoveAccount(id string) {
	s.Accounts = slices.DeleteFunc(slices.Clone(s.Accounts), func(a Account) bool { return a.ID == id })
	if s.AccountID != id {
		return
	}
	s.Account, s.AccountID = "", ""
	if len(s.Accounts) > 0 {
		s.Account, s.AccountID = s.Accounts[0].Name, s.Accounts[0].ID
	}
}

// LoadSettings reads the settings. A missing file gives the defaults. If the
// file is damaged it returns the defaults together with the error, and puts it
// aside, as the next change would replace it and all that is in it.
func (d Dir) LoadSettings() (Settings, error) {
	def := Settings{Design: "minimal", Loader: Vanilla, Scale: 100, Panel: "right", Tabs: "top", Tiles: "medium", GroupLayout: "beside", Sort: "name", ShotSort: "instance",
		PanelWidth: "medium", PanelPicture: "world"}
	s := def
	err := ReadJSON(d.settings(), &s)
	if err != nil || s.MemoryMB == 0 { // only then, as macOS takes a while to tell
		def.MemoryMB = defaultMemory()
		s.MemoryMB = def.MemoryMB
	}
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return def, nil
		}
		if os.Rename(d.settings(), filepath.Join(string(d), damagedName)) == nil {
			err = fmt.Errorf(lang.T("%w. The old file is kept as %s"), err, damagedName)
		}
		return def, err
	}
	s.MemoryMB = min(max(s.MemoryMB, MinMemory), MaxMemory)
	s.Scale = min(max(s.Scale, 80), 150)
	// Older versions knew only one account.
	if s.AccountID != "" && !s.HasAccount(s.AccountID) {
		s.Accounts = append(s.Accounts, Account{s.Account, s.AccountID})
	}
	return s, nil
}

func (d Dir) SaveSettings(s Settings) error { return WriteJSON(d.settings(), s) }
