package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"sl-leap-chat-tui/internal/settings"
)

// The settings window, shown in place of the chat. For now it has one
// setting, the colour scheme; moving through the list previews each scheme,
// enter (or a click) keeps it and saves, esc puts the old one back. A
// palette edited by hand in the settings file shows as a "Custom" entry.

// SaveThemeFunc stores a chosen theme: its name and all of its colours.
type SaveThemeFunc func(name string, colours settings.Palette) error

type settingsWin struct {
	open     bool
	entries  []Theme // the built-in themes, after the custom palette if in use
	cursor   int     // index into entries
	original Theme   // the theme when the window opened
	err      string
}

// useTheme applies the named theme (the default if unknown).
func useTheme(name string) { applyTheme(ThemeByName(name)) }

// WithSettings tells the model where its settings live: path is shown in the
// settings window, save is called when a theme is chosen, and warnings
// (e.g. invalid colours in the file, from UseSettings) are shown there too.
func (m Model) WithSettings(path string, save SaveThemeFunc, warnings ...string) Model {
	m.settingsPath, m.saveTheme, m.settingsWarnings = path, save, warnings
	return m
}

func (m *Model) openSettings() {
	m.closePicker()
	m.settings = settingsWin{open: true, original: theme}
	if theme.Name == customTheme {
		m.settings.entries = append(m.settings.entries, theme)
	}
	m.settings.entries = append(m.settings.entries, Themes...)
	for i, t := range m.settings.entries {
		if t.Name == theme.Name {
			m.settings.cursor = i
		}
	}
	m.input.Blur()
}

// closeSettings closes the window, keeping the theme on screen if keep,
// otherwise putting the original one back.
func (m *Model) closeSettings(keep bool) {
	if !m.settings.open {
		return
	}
	if !keep {
		m.previewTheme(m.settings.original)
	}
	m.settings.open = false
	m.setFocus(m.focus)
}

func (m *Model) previewTheme(t Theme) {
	applyTheme(t)
	m.refreshChat(false) // messages are rendered with the theme's colours
}

// chooseTheme applies entries[i] and saves it, with all its colours.
func (m *Model) chooseTheme(i int) {
	if i < 0 || i >= len(m.settings.entries) {
		return
	}
	t := m.settings.entries[i]
	m.settings.cursor = i
	m.previewTheme(t)
	if m.saveTheme != nil {
		if err := m.saveTheme(t.Name, PaletteOf(t)); err != nil {
			m.settings.err = "couldn't save the settings: " + err.Error()
			return
		}
	}
	m.closeSettings(true)
}

func (m Model) updateSettings(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+o":
		m.closeSettings(false)
	case "up", "k":
		m.settings.cursor = max(m.settings.cursor-1, 0)
		m.previewTheme(m.settings.entries[m.settings.cursor])
	case "down", "j":
		m.settings.cursor = min(m.settings.cursor+1, len(m.settings.entries)-1)
		m.previewTheme(m.settings.entries[m.settings.cursor])
	case "enter", " ":
		m.chooseTheme(m.settings.cursor)
	}
	return m, nil
}

// settingsThemeTop is the first theme's row inside the chat body.
const settingsThemeTop = 2

// settingsScroll is how many lines the settings view is scrolled down so
// the selected theme stays in view when the window is short.
func (m Model) settingsScroll() int {
	return max(settingsThemeTop+m.settings.cursor-m.viewport.Height+1, 0)
}

// themeAt returns the theme on chat-body row y.
func (m Model) themeAt(y int) (int, bool) {
	i := y + m.settingsScroll() - settingsThemeTop
	return i, y >= 0 && i >= 0 && i < len(m.settings.entries)
}

func (m Model) settingsView() string {
	w := m.viewport.Width
	lines := []string{groupStyle.Render("COLOUR SCHEME"), ""}
	for i, t := range m.settings.entries {
		mark := "  "
		if t.Name == m.settings.original.Name {
			mark = onlineStyle.Render("✓ ")
		}
		name := lipgloss.NewStyle().Width(22).MaxWidth(22).Render(t.Title)
		line := mark + name + " " + swatch(t)
		if i == m.settings.cursor {
			line = cursorRowStyle.Width(w).Render(line)
		}
		lines = append(lines, line)
	}
	lines = append(lines, "")
	if len(m.settingsWarnings) > 0 {
		lines = append(lines, offlineStyle.Render("Ignored invalid colours in the settings file: "+strings.Join(m.settingsWarnings, ", ")))
	}
	if m.settings.err != "" {
		lines = append(lines, offlineStyle.Render(m.settings.err))
	}
	if m.settingsPath != "" {
		lines = append(lines, subtleStyle.Render("Saved in "+m.settingsPath+"; edit its \"colors\" for a custom palette"))
	}
	return lipgloss.NewStyle().MaxWidth(w).Render(strings.Join(lines[min(m.settingsScroll(), len(lines)):], "\n"))
}

// swatch shows a theme's main colours.
func swatch(t Theme) string {
	block := func(c lipgloss.Color) string { return lipgloss.NewStyle().Foreground(c).Render("██") }
	out := block(t.Accent) + block(t.Self) + block(t.Online) + " "
	for _, c := range t.Authors[:min(4, len(t.Authors))] {
		out += block(c)
	}
	return out
}
