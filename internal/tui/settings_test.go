package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"sl-leap-chat-tui/internal/settings"
)

func TestSettingsWindow(t *testing.T) {
	defer useTheme("")
	useTheme("pink")
	var saved []string
	fail := false
	var palettes []settings.Palette
	m := sizedModel(t, nil).WithSettings("/x/config.json", func(name string, p settings.Palette) error {
		if fail {
			return errors.New("disk full")
		}
		saved = append(saved, name)
		palettes = append(palettes, p)
		return nil
	})

	// ctrl+o opens it; moving previews; esc puts the old theme back.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO})
	if !m.settings.open || !strings.Contains(ansi.Strip(m.View()), "COLOUR SCHEME") {
		t.Fatal("ctrl+o should open the settings")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if theme.Name != "ocean" {
		t.Fatalf("moving down should preview ocean, got %s", theme.Name)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.settings.open || theme.Name != "pink" || len(saved) != 0 {
		t.Fatalf("esc: open %v, theme %s, saved %v", m.settings.open, theme.Name, saved)
	}

	// enter keeps and saves the selection.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO}, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyEnter})
	if m.settings.open || theme.Name != "forest" || len(saved) != 1 || saved[0] != "forest" {
		t.Fatalf("enter: theme %s, saved %v", theme.Name, saved)
	}
	// Every colour is saved, so the file can be edited into a custom palette.
	if want := PaletteOf(ThemeByName("forest")); !reflect.DeepEqual(palettes[0], want) || palettes[0].Accent == "" || len(palettes[0].Authors) == 0 {
		t.Fatalf("saved palette = %+v", palettes[0])
	}

	// The sidebar's Settings button opens it; clicking a theme saves it.
	r := m.settingsRect()
	if row := []rune(strings.Split(ansi.Strip(m.View()), "\n")[r.y]); string(row[r.x:r.x+r.w]) != settingsLabel {
		t.Fatalf("Settings not drawn at its rect: %q", string(row))
	}
	m = click(t, m, r.x+1, r.y)
	if !m.settings.open || m.settings.original.Name != "forest" {
		t.Fatal("clicking Settings should open it, with forest ticked")
	}
	last := len(Themes) - 1
	m = click(t, m, sidebarWidth+5, m.chatRect().y+3+settingsThemeTop+last)
	if theme.Name != Themes[last].Name || saved[len(saved)-1] != Themes[last].Name || m.settings.open {
		t.Fatalf("click: theme %s, saved %v", theme.Name, saved)
	}

	// A failed save is shown and the window stays open.
	fail = true
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO}, tea.KeyMsg{Type: tea.KeyUp}, tea.KeyMsg{Type: tea.KeyEnter})
	if !m.settings.open || !strings.Contains(ansi.Strip(m.View()), "disk full") {
		t.Fatal("a failed save should be shown")
	}
}

// In a short window the list scrolls to keep the selected theme in view.
func TestSettingsScrollsInShortWindow(t *testing.T) {
	defer useTheme("")
	m := update(t, newSingle(Backend{}), tea.WindowSizeMsg{Width: 80, Height: 14})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO})
	for range len(Themes) {
		m = update(t, m, tea.KeyMsg{Type: tea.KeyDown})
	}
	if !strings.Contains(ansi.Strip(m.View()), Themes[len(Themes)-1].Title) {
		t.Fatalf("last theme should be in view:\n%s", ansi.Strip(m.View()))
	}
	if i, ok := m.themeAt(m.viewport.Height - 1); !ok || i != len(Themes)-1 {
		t.Fatalf("bottom row should be the last theme, got %d %v", i, ok)
	}
}
