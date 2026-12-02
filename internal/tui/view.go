package tui

// Layout and rendering of the whole screen.

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// pane is the bordered box style, highlighted when focused.
func (m Model) pane(focused bool) lipgloss.Style {
	if focused {
		return paneStyle.BorderForeground(accent)
	}
	return paneStyle
}

// bodyHeight is the panes' height: the total minus the account tabs and
// the help line.
func (m Model) bodyHeight() int { return max(m.height-1-m.top(), 6) }

// chatWidth is the right-hand column's width.
func (m Model) chatWidth() int { return max(m.width-sidebarWidth, 20) }

// layout sizes the panes' contents for the window size.
func (m *Model) layout() {
	body := m.bodyHeight()
	m.sidebar.setSize(sidebarWidth-4, body-3) // border (2) + padding (2); last line is "New chat"

	contentW := m.chatWidth() - 4
	chatInner := body - 3 - 2 // input box is 3 tall, chat border is 2
	m.viewport.Width = contentW
	m.viewport.Height = max(chatInner-2, 1)                                 // title + rule
	m.picker.width, m.picker.height = contentW, max(m.viewport.Height-1, 1) // below the filter line
	m.picker.filter.Width = max(contentW-lipgloss.Width(m.picker.filter.Prompt)-1, 1)
	// Leave room for the Send button and a space before it.
	m.input.Width = max(contentW-lipgloss.Width(m.input.Prompt)-1-sendButtonWidth-1, 1)
}

func (m Model) View() string {
	if m.width == 0 {
		return "loading…"
	}
	body := m.bodyHeight()
	chatW := m.chatWidth()

	newChat := newChatStyle.Render("+ New chat")
	if m.picker.open {
		newChat = activeTabStyle.Render("+ New chat")
	}
	settingsBtn := subtleStyle.Render(settingsLabel)
	if m.settings.open {
		settingsBtn = activeTabStyle.Render(settingsLabel)
	}
	footerGap := max(sidebarWidth-4-lipgloss.Width(newChat)-lipgloss.Width(settingsBtn), 1)
	newChat += strings.Repeat(" ", footerGap) + settingsBtn
	side := m.pane(m.focus == focusSidebar).
		Width(sidebarWidth - 2).
		Height(body - 2).
		Render(lipgloss.NewStyle().Height(body-3).MaxHeight(body-3).Render(m.sidebar.View()) + "\n" + newChat)

	title := subtleStyle.Render("sl-leap-chat-tui")
	if m.settings.open {
		title = titleStyle.Render("Settings")
	} else if m.picker.open {
		title = titleStyle.Render("New conversation")
	} else if t := m.sidebar.active; t != nil {
		title = titleStyle.Render(t.Name)
		if g := m.sidebar.activeGroup(); g != nil && g.Name != "" {
			title += subtleStyle.Render("  in " + g.Name)
		}
	}
	title = m.withStatus(title, m.viewport.Width)

	rule := subtleStyle.Render(strings.Repeat("─", m.viewport.Width))
	chatPane := m.pane(false).
		Width(chatW - 2).
		Height(body - 3 - 2).
		Render(title + "\n" + rule + "\n" + m.chatBody())

	button := sendButtonStyle.Render(sendLabel)
	if strings.TrimSpace(m.input.Value()) == "" || m.sidebar.active == nil {
		button = sendButtonDimStyle.Render(sendLabel)
	}
	bar := lipgloss.NewStyle().Width(m.viewport.Width-sendButtonWidth).MaxWidth(m.viewport.Width-sendButtonWidth).
		Render(m.input.View()) + button
	inputPane := m.pane(m.focus == focusInput).
		Width(chatW - 2).
		Render(bar)

	right := lipgloss.JoinVertical(lipgloss.Left, chatPane, inputPane)
	tabs, _ := m.accountTabs()
	return tabs + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, side, right) + "\n" + m.helpLine()
}

// withStatus right-aligns a connection indicator after title. When
// connected it also names the interface used for IMs, e.g. "● viewer · imapi".
func (m Model) withStatus(title string, width int) string {
	ind := offlineStyle.Render("○ offline")
	if m.status.Connected {
		ind = onlineStyle.Render("● viewer")
		if iface := m.imInterface(); iface != "" {
			ind += subtleStyle.Render(" · " + iface)
		}
	}
	gap := width - lipgloss.Width(title) - lipgloss.Width(ind)
	if gap < 1 {
		return title
	}
	return title + strings.Repeat(" ", gap) + ind
}

// providerLabels shortens provider names for the header. localchat isn't
// shown: nearby chat always uses it.
var providerLabels = map[string]string{"imapi": "imapi", "uiscrape": "scrape", "demo": "demo"}

// imInterface names the interface in use for conversations other than
// nearby chat, or "" if there's none (or it isn't known yet).
func (m Model) imInterface() string {
	var names []string
	for _, p := range m.providers {
		if p == "localchat" {
			continue
		}
		if l, ok := providerLabels[p]; ok {
			p = l
		}
		names = append(names, p)
	}
	return strings.Join(names, ", ")
}

// chatBody is the message area, or the new-conversation picker.
func (m Model) chatBody() string {
	// Whatever is shown must fit the message area, or the pane would grow
	// and push the chat bar off the screen.
	fit := lipgloss.NewStyle().MaxHeight(m.viewport.Height)
	if m.settings.open {
		return fit.Render(m.settingsView())
	}
	if m.picker.open {
		return fit.Render(m.picker.View())
	}
	return m.withJumpButton(m.viewport.View())
}

func (m Model) helpLine() string {
	var h string
	if m.settings.open {
		h = "↑↓ move • enter choose scheme / toggle module • esc close"
	} else if m.picker.open {
		h = "type to filter • ↑↓ select • enter start • esc cancel"
	} else if m.focus == focusSidebar {
		h = "↑↓ move • enter fold group • tab chat • ctrl+n new • ctrl+o settings • q quit"
	} else {
		h = "enter send • tab focus • ctrl+←→ account • ctrl+n new • ctrl+o settings • ctrl+c quit"
	}
	return subtleStyle.MaxWidth(m.width).Render(" " + h)
}
