package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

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

func TestSettingsModuleCheckboxes(t *testing.T) {
	defer useTheme("")
	useTheme("pink")
	type call struct {
		name string
		on   bool
	}
	var calls []call
	var fail error
	m := update(t, newSingle(Backend{}), tea.WindowSizeMsg{Width: 120, Height: 40})
	m = m.WithModules([]ModuleOption{{Name: "chatlog", Title: "Chat log", Description: "Write chat to /logs"}},
		func(name string, on bool) error {
			if fail != nil {
				return fail
			}
			calls = append(calls, call{name, on})
			return nil
		})

	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO})
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "MODULES") || !strings.Contains(view, "[ ] Chat log") {
		t.Fatalf("modules not shown:\n%s", view)
	}

	// Moving past the schemes reaches the module and shows the scheme in
	// use again; enter ticks it and the window stays open.
	for range len(Themes) {
		m = update(t, m, tea.KeyMsg{Type: tea.KeyDown})
	}
	if theme.Name != "pink" {
		t.Fatalf("on a module the scheme in use should show, got %s", theme.Name)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(calls) != 1 || calls[0] != (call{"chatlog", true}) || !m.modules[0].Enabled || !m.settings.open {
		t.Fatalf("enter: calls %v, enabled %v, open %v", calls, m.modules[0].Enabled, m.settings.open)
	}
	if !strings.Contains(ansi.Strip(m.View()), "[✓] Chat log") {
		t.Fatal("ticked box not shown")
	}

	// Clicking the row unticks it.
	row := m.settingsRow(len(m.settings.entries))
	m = click(t, m, sidebarWidth+5, m.chatRect().y+3+row)
	if len(calls) != 2 || calls[1] != (call{"chatlog", false}) || m.modules[0].Enabled {
		t.Fatalf("click: calls %v, enabled %v", calls, m.modules[0].Enabled)
	}

	// A failed toggle is shown and changes nothing.
	fail = errors.New("disk full")
	m = update(t, m, tea.KeyMsg{Type: tea.KeySpace})
	if m.modules[0].Enabled || !strings.Contains(ansi.Strip(m.View()), "disk full") {
		t.Fatal("a failed toggle should be shown and leave the box unticked")
	}
	fail = nil

	// A module that stops with an error is unticked, with the reason.
	m = update(t, m, tea.KeyMsg{Type: tea.KeySpace}, ModuleFailed{Name: "chatlog", Err: errors.New("permission denied")})
	if m.modules[0].Enabled || !strings.Contains(ansi.Strip(m.View()), "stopped: permission denied") {
		t.Fatalf("failure not shown:\n%s", ansi.Strip(m.View()))
	}
	// Its error line belongs to it: clicking there toggles it too.
	m = click(t, m, sidebarWidth+5, m.chatRect().y+3+row+1)
	if !m.modules[0].Enabled || m.modules[0].Err != "" {
		t.Fatal("clicking the error line should start it again and clear the error")
	}
}

// Every part of the selected row has the highlight background: a styled
// part ends with a reset, so whatever follows one must set it again.
func TestSettingsSelectedRowIsHighlightedThroughout(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(prev)
	defer useTheme("")
	useTheme("pink")

	m := update(t, newSingle(Backend{}), tea.WindowSizeMsg{Width: 110, Height: 30})
	m = m.WithModules([]ModuleOption{
		{Name: "a", Title: "Chat log", Description: "Log chat", Enabled: true},
		{Name: "b", Title: "Event log", Description: "Log events"},
	}, nil)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO})
	bg := "48;5;" + string(ThemeByName("pink").CursorBg)
	for item := range m.settingsItems() {
		m.settings.cursor = item
		lines, rows := m.settingsLines()
		line := lines[rows[item]]
		for i, part := range strings.Split(line, "\x1b[0m") {
			if ansi.Strip(part) == "" {
				continue
			}
			if !strings.HasPrefix(part, "\x1b[") || !strings.Contains(strings.SplitN(part, "m", 2)[0], bg) {
				t.Fatalf("item %d: part %d %q of %q isn't highlighted", item, i, part, line)
			}
		}
	}
}
