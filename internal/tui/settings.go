package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"sl-leap-chat-tui/internal/settings"
)

// The settings window, shown in place of the chat. It has two lists, which
// the cursor moves through as one:
//
//   - the colour scheme: moving through the list previews each scheme,
//     enter (or a click) keeps it and saves, esc puts the old one back. A
//     palette edited by hand in the settings file shows as a "Custom" entry.
//   - modules, each with a checkbox: enter, space or a click turns it on or
//     off and saves that straight away, leaving the window open.

// SaveThemeFunc stores a chosen theme: its name and all of its colours.
type SaveThemeFunc func(name string, colours settings.Palette) error

// ModuleOption is a module as the settings window shows it.
type ModuleOption struct {
	Name        string // its key in the settings file
	Title       string
	Description string
	Enabled     bool
	Err         string // why it stopped, if it failed
}

// ToggleModuleFunc turns a module on or off and saves that.
type ToggleModuleFunc func(name string, on bool) error

// ModuleFailed tells the UI that a module stopped with an error.
type ModuleFailed struct {
	Name string
	Err  error
}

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

// WithModules lists the modules in the settings window; toggle is called
// when one is turned on or off.
func (m Model) WithModules(opts []ModuleOption, toggle ToggleModuleFunc) Model {
	m.modules, m.toggleModule = append([]ModuleOption(nil), opts...), toggle
	return m
}

// moduleFailed shows that a module stopped: unticked, with the reason.
func (m *Model) moduleFailed(msg ModuleFailed) {
	for i := range m.modules {
		if m.modules[i].Name == msg.Name {
			m.modules[i].Enabled = false
			m.modules[i].Err = msg.Err.Error()
		}
	}
}

// toggleModuleAt turns modules[i] on or off.
func (m *Model) toggleModuleAt(i int) {
	if i < 0 || i >= len(m.modules) {
		return
	}
	mod := &m.modules[i]
	m.settings.cursor = len(m.settings.entries) + i
	if m.toggleModule != nil {
		if err := m.toggleModule(mod.Name, !mod.Enabled); err != nil {
			m.settings.err = "couldn't change " + mod.Title + ": " + err.Error()
			return
		}
	}
	mod.Enabled = !mod.Enabled
	mod.Err = ""
	m.settings.err = ""
}

// settingsItems is how many rows the cursor moves over.
func (m Model) settingsItems() int { return len(m.settings.entries) + len(m.modules) }

// moveSettings moves the cursor by d, previewing the scheme under it (or
// showing the one in use while it's on the modules).
func (m *Model) moveSettings(d int) {
	m.settings.cursor = max(min(m.settings.cursor+d, m.settingsItems()-1), 0)
	if c := m.settings.cursor; c < len(m.settings.entries) {
		m.previewTheme(m.settings.entries[c])
	} else if theme.Name != m.settings.original.Name {
		m.previewTheme(m.settings.original)
	}
}

// activateSettings chooses the scheme or toggles the module at item i.
func (m *Model) activateSettings(i int) {
	if i < len(m.settings.entries) {
		m.chooseTheme(i)
	} else {
		m.toggleModuleAt(i - len(m.settings.entries))
	}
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
		m.moveSettings(-1)
	case "down", "j":
		m.moveSettings(1)
	case "enter", " ", "space":
		m.activateSettings(m.settings.cursor)
	}
	return m, nil
}

// settingsThemeTop is the first theme's row inside the chat body.
const settingsThemeTop = 2

// settingsRow is the row item i of the cursor starts on.
func (m Model) settingsRow(i int) int {
	if i < len(m.settings.entries) {
		return settingsThemeTop + i
	}
	_, rows := m.settingsLines()
	return rows[i]
}

// settingsScroll is how many lines the settings view is scrolled down so
// the selected item stays in view when the window is short.
func (m Model) settingsScroll() int {
	return max(m.settingsRow(m.settings.cursor)-m.viewport.Height+1, 0)
}

// settingsItemAt returns the item (theme or module) on chat-body row y.
func (m Model) settingsItemAt(y int) (int, bool) {
	if y < 0 {
		return 0, false
	}
	y += m.settingsScroll()
	_, rows := m.settingsLines()
	for i, top := range rows {
		height := 1
		if j := i - len(m.settings.entries); j >= 0 {
			height = m.moduleHeight(j)
		}
		if y >= top && y < top+height {
			return i, true
		}
	}
	return 0, false
}

// themeAt returns the theme on chat-body row y.
func (m Model) themeAt(y int) (int, bool) {
	i, ok := m.settingsItemAt(y)
	return i, ok && i < len(m.settings.entries)
}

// moduleHeight is how many rows module i takes: its line, and its error.
func (m Model) moduleHeight(i int) int {
	if m.modules[i].Err != "" {
		return 2
	}
	return 1
}

func (m Model) settingsView() string {
	lines, _ := m.settingsLines()
	return lipgloss.NewStyle().MaxWidth(m.viewport.Width).Render(strings.Join(lines[min(m.settingsScroll(), len(lines)):], "\n"))
}

// settingsLines renders the settings window's lines, and says which line
// each item of the cursor starts on.
func (m Model) settingsLines() ([]string, []int) {
	w := m.viewport.Width
	lines := []string{groupStyle.Render("COLOUR SCHEME"), ""}
	var rows []int
	for i, t := range m.settings.entries {
		hl := highlight(i == m.settings.cursor)
		mark := hl(lipgloss.NewStyle()).Render("  ")
		if t.Name == m.settings.original.Name {
			mark = hl(onlineStyle).Render("✓ ")
		}
		name := hl(lipgloss.NewStyle().Width(22).MaxWidth(22)).Render(t.Title)
		line := mark + name + hl(lipgloss.NewStyle()).Render(" ") + swatch(t, hl)
		if i == m.settings.cursor {
			line = cursorRowStyle.Width(w).Render(line)
		}
		rows = append(rows, len(lines))
		lines = append(lines, line)
	}
	if len(m.modules) > 0 {
		lines = append(lines, "", groupStyle.Render("MODULES"), "")
		for i, mod := range m.modules {
			selected := len(m.settings.entries)+i == m.settings.cursor
			hl := highlight(selected)
			plain := hl(lipgloss.NewStyle())
			tick := plain.Render(" ")
			if mod.Enabled {
				tick = hl(onlineStyle).Render("✓")
			}
			box := plain.Render("[") + tick + plain.Render("] ")
			name := hl(lipgloss.NewStyle().Width(14).MaxWidth(14)).Render(mod.Title)
			line := box + name + plain.Render(" ") + hl(subtleStyle).Render(mod.Description)
			if selected {
				line = cursorRowStyle.Width(w).Render(ansi.Truncate(line, w, "…"))
			}
			rows = append(rows, len(lines))
			lines = append(lines, line)
			if mod.Err != "" {
				lines = append(lines, "    "+offlineStyle.Render("stopped: "+mod.Err))
			}
		}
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
	return lines, rows
}

// highlight returns a function that gives a style the highlighted row's
// background if selected. Every styled part of a highlighted row needs it:
// each part ends with a reset, which would end the row's background too.
func highlight(selected bool) func(lipgloss.Style) lipgloss.Style {
	return func(st lipgloss.Style) lipgloss.Style {
		if selected {
			return st.Background(theme.CursorBg)
		}
		return st
	}
}

// swatch shows a theme's main colours; hl highlights it on the selected row.
func swatch(t Theme, hl func(lipgloss.Style) lipgloss.Style) string {
	block := func(c lipgloss.Color) string { return hl(lipgloss.NewStyle().Foreground(c)).Render("██") }
	out := block(t.Accent) + block(t.Self) + block(t.Online) + hl(lipgloss.NewStyle()).Render(" ")
	for _, c := range t.Authors[:min(4, len(t.Authors))] {
		out += block(c)
	}
	return out
}
