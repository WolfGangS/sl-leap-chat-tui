package tui

// The chat pane: sending, receiving, history, the "jump to latest" button
// and rendering messages.

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"sl-leap-chat-tui/internal/chat"
)

// send hands the input text to the backend.
func (m *Model) send() {
	text := strings.TrimSpace(m.input.Value())
	t := m.sidebar.active
	if text == "" || t == nil {
		return
	}
	var err error
	if m.backend.Send != nil {
		err = m.backend.Send(t.ID, text)
	}
	if err != nil {
		// Keep the text so it can be re-sent.
		m.deliver(chat.MessageReceived{SessionID: t.ID, Message: chat.Message{
			Author: "sl-leap-chat-tui", Text: "⚠ not sent: " + err.Error(), Time: time.Now(), System: true,
		}})
		return
	}
	m.input.Reset()
}

// showJump reports whether the newest message is below the view.
func (m Model) showJump() bool { return m.sidebar.active != nil && !m.viewport.AtBottom() }

func (m Model) jumpLabel() string {
	if m.newBelow > 0 {
		return fmt.Sprintf(" ↓ %d new ", m.newBelow)
	}
	return " ↓ Latest "
}

// jumpButtonRect is the button's place: the top-right of the message area,
// below the chat pane's border, title and rule.
func (m Model) jumpButtonRect() rect {
	w := lipgloss.Width(m.jumpLabel())
	return rect{sidebarWidth + m.chatWidth() - 2 - w, m.top() + 3, w, 1}
}

func (m *Model) gotoBottom() {
	m.viewport.GotoBottom()
	m.newBelow = 0
}

// syncBottom forgets the new-message count once scrolled back down.
func (m *Model) syncBottom() {
	if m.viewport.AtBottom() {
		m.newBelow = 0
	}
}

// withJumpButton draws the button over the right end of the first line.
func (m Model) withJumpButton(view string) string {
	if !m.showJump() {
		return view
	}
	label := jumpButtonStyle.Render(m.jumpLabel())
	w, bw := m.viewport.Width, lipgloss.Width(label)
	lines := strings.SplitN(view, "\n", 2)
	first := lipgloss.NewStyle().MaxWidth(max(w-bw, 0)).Render(lines[0])
	lines[0] = first + strings.Repeat(" ", max(w-bw-lipgloss.Width(first), 0)) + label
	return strings.Join(lines, "\n")
}

// addHistory puts a session's earlier messages before the ones it has,
// showing only the newest initialHistory of them.
func (m *Model) addHistory(ev chat.HistoryLoaded) {
	t := m.sidebar.tabByID(ev.SessionID)
	if t == nil || len(ev.Messages) == 0 {
		return
	}
	t.Messages = append(append([]chat.Message{}, ev.Messages...), t.Messages...)
	t.Hidden += len(ev.Messages) - min(initialHistory, len(ev.Messages))
	if t == m.sidebar.active && !m.background {
		m.refreshKeepingPlace()
	}
}

// revealAtTop shows more history once the chat is scrolled to the top.
func (m *Model) revealAtTop() {
	t := m.sidebar.active
	if t == nil || t.Hidden == 0 || !m.viewport.AtTop() {
		return
	}
	t.Hidden -= min(revealPage, t.Hidden)
	m.refreshKeepingPlace()
}

// refreshKeepingPlace re-renders after lines were added at the top, keeping
// the same messages in view (or staying at the bottom if it was there).
func (m *Model) refreshKeepingPlace() {
	atBottom := m.viewport.AtBottom()
	before, offset := m.viewport.TotalLineCount(), m.viewport.YOffset
	m.refreshChat(false)
	if !atBottom {
		m.viewport.SetYOffset(offset + m.viewport.TotalLineCount() - before)
	}
}

func (m *Model) deliver(ev chat.MessageReceived) {
	t := m.sidebar.tabByID(ev.SessionID)
	if t == nil {
		return // session not open (anymore)
	}
	t.Messages = append(t.Messages, ev.Message)
	switch {
	case t == m.sidebar.active && !m.background:
		m.refreshChat(ev.Message.Self)
		if !m.viewport.AtBottom() {
			m.newBelow++
		}
	case !ev.Message.Self:
		t.Unread++
	}
}

func (m *Model) refreshChat(forceBottom bool) {
	if m.viewport.Width <= 0 || m.background {
		return
	}
	t := m.sidebar.active
	if t == nil {
		m.viewport.SetContent(m.emptyState())
		return
	}
	atBottom := m.viewport.AtBottom()

	var b strings.Builder
	shown := t.Messages[min(t.Hidden, len(t.Messages)):]
	switch {
	case t.Hidden > 0:
		b.WriteString(subtleStyle.Render(fmt.Sprintf("↑ %d older messages; scroll up to see more", t.Hidden)))
		if len(shown) > 0 {
			b.WriteByte('\n')
		}
	case len(shown) == 0:
		b.WriteString(subtleStyle.Render("No messages yet."))
	}
	wrap := lipgloss.NewStyle().Width(m.viewport.Width)
	now := m.now()
	for i, msg := range shown {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(wrap.Render(renderMessage(msg, now)))
	}
	m.viewport.SetContent(b.String())
	if forceBottom || atBottom {
		m.gotoBottom()
	}
}

// timestamp formats a message time: "15:04", with the date in front as
// "06/01/02 15:04" (YY/MM/DD) once the message is more than a day old.
func timestamp(t, now time.Time) string {
	if t.IsZero() {
		return "--:--"
	}
	t = t.Local()
	if now.Sub(t) > 24*time.Hour {
		return t.Format("06/01/02 15:04")
	}
	return t.Format("15:04")
}

func renderMessage(msg chat.Message, now time.Time) string {
	ts := timeStyle.Render(timestamp(msg.Time, now))
	author := lipgloss.NewStyle().Bold(true).Foreground(colorFor(msg.Author))
	switch {
	case msg.Self:
		author = selfStyle
	case msg.System:
		author = systemStyle
	}
	if msg.Emote {
		return ts + " " + emoteStyle.Render("* ") + author.Render(msg.Author) + " " + emoteStyle.Render(msg.Text)
	}
	text := msg.Text
	if msg.System {
		text = systemTextStyle.Render(text)
	}
	return ts + " " + author.Render(msg.Author) + " " + text
}

func (m Model) emptyState() string {
	lines := []string{
		titleStyle.Render("No open conversations"),
		"",
		m.status.Detail,
	}
	if !m.status.Connected {
		lines = append(lines, "",
			"Start the viewer with sl-leap-chat-tui as a LEAP plugin:",
			"",
			"  "+selfStyle.Render(`--leap "sl-leap-chat-tui bridge"`),
			"",
			"See the README for details.")
	}
	return lipgloss.NewStyle().Width(m.viewport.Width).Render(strings.Join(lines, "\n"))
}
