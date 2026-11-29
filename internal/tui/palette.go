package tui

import (
	"fmt"
	"reflect"
	"regexp"
	"strconv"

	"github.com/charmbracelet/lipgloss"

	"sl-leap-chat-tui/internal/settings"
)

// The settings file stores the palette as individual colours, so a custom
// palette is a matter of editing it. Picking a theme writes all of them.

// customTheme names a palette that isn't one of the built-in themes.
const customTheme = "custom"

// colourFields pairs each palette entry with its theme colour.
func colourFields(p *settings.Palette, t *Theme) []struct {
	key   string
	value *string
	col   *lipgloss.Color
} {
	type f = struct {
		key   string
		value *string
		col   *lipgloss.Color
	}
	return []f{
		{"accent", &p.Accent, &t.Accent},
		{"on_accent", &p.OnAccent, &t.OnAccent},
		{"dim", &p.Dim, &t.Dim},
		{"text", &p.Text, &t.Text},
		{"time", &p.Time, &t.Time},
		{"self", &p.Self, &t.Self},
		{"system", &p.System, &t.System},
		{"system_text", &p.SystemText, &t.SystemText},
		{"online", &p.Online, &t.Online},
		{"offline", &p.Offline, &t.Offline},
		{"group", &p.Group, &t.Group},
		{"cursor_bg", &p.CursorBg, &t.CursorBg},
		{"button_dim", &p.ButtonDim, &t.ButtonDim},
		{"button_bg", &p.ButtonBg, &t.ButtonBg},
		{"jump", &p.Jump, &t.Jump},
	}
}

// PaletteOf returns a theme's colours as written to the settings file.
func PaletteOf(t Theme) settings.Palette {
	var p settings.Palette
	for _, f := range colourFields(&p, &t) {
		*f.value = string(*f.col)
	}
	for _, c := range t.Authors {
		p.Authors = append(p.Authors, string(c))
	}
	return p
}

var colourRe = regexp.MustCompile(`^(?:[0-9]{1,3}|#[0-9a-fA-F]{3}|#[0-9a-fA-F]{6})$`)

// validColour accepts terminal 256-colour codes ("212") and hex ("#ff8800").
func validColour(s string) bool {
	if !colourRe.MatchString(s) {
		return false
	}
	if s[0] != '#' {
		n, _ := strconv.Atoi(s)
		return n <= 255
	}
	return true
}

// themeFromPalette builds a theme from p, taking colours that are unset or
// invalid from base. It returns a note for each invalid colour.
func themeFromPalette(p settings.Palette, base Theme) (Theme, []string) {
	t := base
	t.Authors = append([]lipgloss.Color{}, base.Authors...)
	var problems []string
	for _, f := range colourFields(&p, &t) {
		switch {
		case *f.value == "":
		case validColour(*f.value):
			*f.col = lipgloss.Color(*f.value)
		default:
			problems = append(problems, fmt.Sprintf("%s: %q", f.key, *f.value))
		}
	}
	if len(p.Authors) > 0 {
		var authors []lipgloss.Color
		for i, c := range p.Authors {
			if validColour(c) {
				authors = append(authors, lipgloss.Color(c))
			} else {
				problems = append(problems, fmt.Sprintf("authors[%d]: %q", i, c))
			}
		}
		if len(authors) > 0 {
			t.Authors = authors
		}
	}

	// Name it after the built-in theme it matches, if any.
	t.Name, t.Title = customTheme, "Custom (from file)"
	for _, preset := range Themes {
		if reflect.DeepEqual(PaletteOf(preset), PaletteOf(t)) {
			t.Name, t.Title = preset.Name, preset.Title
		}
	}
	return t, problems
}

// UseSettings applies the saved colours: the theme named in s, with any
// colours in s.Colors on top. Call it before starting the UI. It returns a
// note for each colour that was invalid (and ignored).
func UseSettings(s settings.Settings) []string {
	base := ThemeByName(s.Theme)
	if s.Colors == nil {
		applyTheme(base)
		return nil
	}
	t, problems := themeFromPalette(*s.Colors, base)
	applyTheme(t)
	return problems
}
