package tui

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"sl-leap-chat-tui/internal/settings"
)

// A built-in theme's palette comes back as that theme.
func TestPaletteRoundTrip(t *testing.T) {
	for _, preset := range Themes {
		got, problems := themeFromPalette(PaletteOf(preset), Themes[0])
		if len(problems) != 0 || got.Name != preset.Name || !reflect.DeepEqual(PaletteOf(got), PaletteOf(preset)) {
			t.Errorf("%s: got %s, problems %v", preset.Name, got.Name, problems)
		}
	}
}

// A hand-edited palette overrides only what it sets; invalid colours are
// reported and fall back to the theme's.
func TestCustomPalette(t *testing.T) {
	base := ThemeByName("ocean")
	got, problems := themeFromPalette(settings.Palette{
		Accent:  "#ff8800",
		Self:    "blue", // not a colour code
		Time:    "999",  // out of range
		Authors: []string{"#abc", "nope", "200"},
	}, base)

	if got.Name != customTheme || got.Accent != "#ff8800" || got.Self != base.Self || got.Time != base.Time || got.Dim != base.Dim {
		t.Fatalf("theme = %+v", got)
	}
	if want := []lipgloss.Color{"#abc", "200"}; !reflect.DeepEqual(got.Authors, want) {
		t.Fatalf("authors = %v", got.Authors)
	}
	if len(problems) != 3 || !strings.Contains(strings.Join(problems, " "), `self: "blue"`) {
		t.Fatalf("problems = %v", problems)
	}
}

func TestUseSettings(t *testing.T) {
	defer useTheme("")
	if p := UseSettings(settings.Settings{Theme: "sunset"}); p != nil || theme.Name != "sunset" {
		t.Fatalf("named theme: %s %v", theme.Name, p)
	}
	UseSettings(settings.Settings{Theme: "sunset", Colors: &settings.Palette{Accent: "1"}})
	if theme.Name != customTheme || theme.Accent != "1" || theme.Self != ThemeByName("sunset").Self {
		t.Fatalf("custom on sunset: %+v", theme)
	}
}

// Picking a theme writes every colour to the file, and the file then
// brings it back; a hand edit to it shows as Custom.
func TestThemeThroughTheFile(t *testing.T) {
	defer useTheme("")
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, _ := settings.Load(path)
	UseSettings(cfg)
	m := update(t, newSingle(Backend{}), tea.WindowSizeMsg{Width: 90, Height: 24})
	m = m.WithSettings(path, func(name string, p settings.Palette) error {
		cfg.Theme, cfg.Colors = name, &p
		return settings.Save(path, cfg)
	})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO}, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyEnter})

	loaded, err := settings.Load(path)
	if err != nil || loaded.Theme != "ocean" || loaded.Colors == nil || loaded.Colors.Accent != string(ThemeByName("ocean").Accent) {
		t.Fatalf("file = %+v %v", loaded, err)
	}

	// Edit one colour by hand: the theme comes back custom, and the window
	// shows it ticked, first; esc keeps it.
	loaded.Colors.Accent = "#123456"
	settings.Save(path, loaded)
	reloaded, _ := settings.Load(path)
	UseSettings(reloaded)
	m = update(t, newSingle(Backend{}), tea.WindowSizeMsg{Width: 90, Height: 24}, tea.KeyMsg{Type: tea.KeyCtrlO})
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "✓ Custom (from file)") || m.settings.cursor != 0 {
		t.Fatalf("custom entry missing:\n%s", v)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyEsc})
	if theme.Name != customTheme || theme.Accent != "#123456" {
		t.Fatalf("esc should keep the custom palette, got %s %s", theme.Name, theme.Accent)
	}
}

// Invalid colours in the file are shown in the settings window.
func TestSettingsShowsColourWarnings(t *testing.T) {
	defer useTheme("")
	warnings := UseSettings(settings.Settings{Colors: &settings.Palette{Accent: "pinkish"}})
	m := update(t, newSingle(Backend{}).WithSettings("/x", nil, warnings...), tea.WindowSizeMsg{Width: 120, Height: 30}, tea.KeyMsg{Type: tea.KeyCtrlO})
	if v := ansi.Strip(m.View()); !strings.Contains(v, `accent: "pinkish"`) {
		t.Fatalf("warning not shown:\n%s", v)
	}
}
