package tui

// Screen regions and mouse handling.

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// rect is a screen region in terminal cells.
type rect struct{ x, y, w, h int }

// The regions below must match the boxes drawn in View.

func (m Model) sidebarRect() rect { return rect{0, m.top(), sidebarWidth, m.bodyHeight()} }

func (m Model) chatRect() rect { return rect{sidebarWidth, m.top(), m.chatWidth(), m.bodyHeight() - 3} }

func (m Model) inputRect() rect {
	return rect{sidebarWidth, m.top() + m.bodyHeight() - 3, m.chatWidth(), 3}
}

// sendButtonRect is the Send button at the right end of the chat bar's
// content line (inside the border and padding).
func (m Model) sendButtonRect() rect {
	contentRight := sidebarWidth + m.chatWidth() - 2
	return rect{contentRight - sendButtonWidth, m.top() + m.bodyHeight() - 2, sendButtonWidth, 1}
}

const sendLabel = " Send "

var sendButtonWidth = lipgloss.Width(sendLabel)

const wheelStep = 3

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	isWheel := msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown
	isClick := msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress

	switch {
	case msg.Y < m.top():
		if isClick {
			m.clickAccountTab(msg.X)
		}

	case m.newChatRect().contains(msg.X, msg.Y):
		if isClick {
			m.closeSettings(false)
			m.openPicker()
		}

	case m.settingsRect().contains(msg.X, msg.Y):
		if isClick {
			if m.settings.open {
				m.closeSettings(false)
			} else {
				m.openSettings()
			}
		}

	case m.settings.open && m.chatRect().contains(msg.X, msg.Y):
		// The body starts below the pane's border, title and rule.
		if i, ok := m.settingsItemAt(msg.Y - m.chatRect().y - 3); ok && isClick {
			m.activateSettings(i)
		}

	case m.picker.open && m.chatRect().contains(msg.X, msg.Y):
		if isWheel {
			if msg.Button == tea.MouseButtonWheelUp {
				m.picker.scroll(-wheelStep)
			} else {
				m.picker.scroll(wheelStep)
			}
		} else if isClick {
			// The list starts below the title, rule and filter line.
			if i, ok := m.picker.contactAt(msg.Y - m.chatRect().y - 4); ok {
				m.picker.cursor = i
				m.startSelected()
			}
		}

	case m.sidebarRect().contains(msg.X, msg.Y):
		if isWheel {
			if msg.Button == tea.MouseButtonWheelUp {
				m.sidebar.scroll(-wheelStep)
			} else {
				m.sidebar.scroll(wheelStep)
			}
			return m, nil
		}
		if !isClick {
			return m, nil
		}
		// Content starts one line below the top border.
		res, changed := m.sidebar.click(msg.Y - m.sidebarRect().y - 1)
		if changed {
			m.sidebar.active.Unread = 0
			m.refreshChat(true)
		}
		switch res {
		case clickTab:
			m.closePicker()
			m.setFocus(focusInput) // ready to type in the new tab
		case clickNone:
			m.setFocus(focusSidebar)
		}

	case m.showJump() && m.jumpButtonRect().contains(msg.X, msg.Y) && isClick:
		m.gotoBottom()

	case m.chatRect().contains(msg.X, msg.Y):
		if isWheel {
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			if msg.Button == tea.MouseButtonWheelUp {
				m.revealAtTop()
			}
			m.syncBottom()
			return m, cmd
		}
		if isClick {
			m.setFocus(focusInput)
		}

	case m.sendButtonRect().contains(msg.X, msg.Y):
		if isClick {
			m.setFocus(focusInput)
			m.send()
		}

	case m.inputRect().contains(msg.X, msg.Y):
		if isClick {
			m.setFocus(focusInput)
		}
	}
	return m, nil
}

// newChatRect is "+ New chat" at the bottom left of the sidebar.
func (m Model) newChatRect() rect {
	return rect{1, m.top() + m.bodyHeight() - 2, 12, 1}
}

const settingsLabel = "Settings"

// settingsRect is "Settings" at the bottom right of the sidebar.
func (m Model) settingsRect() rect {
	w := lipgloss.Width(settingsLabel)
	return rect{sidebarWidth - 2 - w, m.top() + m.bodyHeight() - 2, w, 1}
}
