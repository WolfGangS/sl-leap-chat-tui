// Package settings loads and saves the TUI's settings in a JSON file in the
// user's config folder:
//
//   - Linux:   $XDG_CONFIG_HOME/sl-leap-chat-tui/config.json (~/.config/...)
//   - macOS:   ~/Library/Application Support/sl-leap-chat-tui/config.json
//   - Windows: %AppData%\sl-leap-chat-tui\config.json
//
// Keys this version doesn't know are kept when saving, so settings added by
// a newer version survive an older one writing the file.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Settings is everything the TUI remembers between runs.
type Settings struct {
	// Theme names the colour scheme last picked (see tui.Themes). Empty
	// means the default.
	Theme string `json:"theme,omitempty"`

	// Colors is the palette in use. Picking a theme fills it in; it can be
	// edited by hand for a custom palette. Colours left out come from Theme.
	Colors *Palette `json:"colors,omitempty"`

	// Modules says which modules are enabled, by name (e.g. "chatlog").
	// Modules not listed are off.
	Modules map[string]bool `json:"modules,omitempty"`

	// other holds keys this version doesn't know, to write them back as is.
	other map[string]json.RawMessage
}

// Palette is every colour the TUI uses. Each is a terminal 256-colour code
// ("212") or a hex colour ("#ff8800"); empty means "the theme's".
type Palette struct {
	Accent     string   `json:"accent,omitempty"`      // titles, the active tab, badges, focused borders
	OnAccent   string   `json:"on_accent,omitempty"`   // text drawn on the accent colour
	Dim        string   `json:"dim,omitempty"`         // unfocused borders, hints
	Text       string   `json:"text,omitempty"`        // conversation names
	Time       string   `json:"time,omitempty"`        // message times
	Self       string   `json:"self,omitempty"`        // your own name
	System     string   `json:"system,omitempty"`      // "Second Life" and object names
	SystemText string   `json:"system_text,omitempty"` // their messages
	Online     string   `json:"online,omitempty"`
	Offline    string   `json:"offline,omitempty"` // also errors
	Group      string   `json:"group,omitempty"`   // group headers in the tab list
	CursorBg   string   `json:"cursor_bg,omitempty"`
	ButtonDim  string   `json:"button_dim,omitempty"` // a disabled button's text
	ButtonBg   string   `json:"button_bg,omitempty"`  // and background
	Jump       string   `json:"jump,omitempty"`       // the "↓ Latest" button
	Authors    []string `json:"authors,omitempty"`    // colours for people's names
}

// known lists the JSON keys Settings handles itself.
var known = []string{"theme", "colors", "modules"}

// Dir is the folder the settings file is in.
func Dir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sl-leap-chat-tui"), nil
}

// Path is where the settings file lives.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads the settings file at path. A missing file gives the defaults.
func Load(path string) (Settings, error) {
	var s Settings
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", path, err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err == nil {
		for _, k := range known {
			delete(all, k)
		}
		s.other = all
	}
	return s, nil
}

// Save writes the settings to path, creating its folder. It writes a temporary
// file and renames it over the old one, so a crash can't leave half a file.
func Save(path string, s Settings) error {
	own, err := json.Marshal(s)
	if err != nil {
		return err
	}
	all := map[string]json.RawMessage{}
	for k, v := range s.other {
		all[k] = v
	}
	var mine map[string]json.RawMessage
	if err := json.Unmarshal(own, &mine); err != nil {
		return err
	}
	for _, k := range known {
		delete(all, k)
	}
	for k, v := range mine {
		all[k] = v
	}
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
