// Package tui implements the terminal UI: a grouped tab list on the left and
// a chat pane with an input bar on the right.
//
// The UI is fed by a backend through chat.* events sent with
// (*tea.Program).Send (chat.Reset, chat.SessionOpened, chat.SessionClosed,
// chat.MessageReceived, chat.Status), and reports what the user types
// through the SendFunc passed to New.
package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"sl-leap-chat-tui/internal/chat"
)

const sidebarWidth = 30 // outer width, including border

// History: a conversation first shows its last initialHistory messages of
// history; scrolling up past the top reveals revealPage more at a time.
const (
	initialHistory = 10
	revealPage     = 20
)

type focusArea int

const (
	focusSidebar focusArea = iota
	focusInput
)

// SendFunc is called when the user sends text to a session. It runs on the
// UI goroutine, so it must not block. A returned error is shown in the chat.
//
// The UI does not add sent messages itself: the backend echoes them back
// as chat.MessageReceived once the viewer has actually sent them.
type SendFunc func(sessionID, text string) error

// Backend is what the UI asks of whatever feeds it. All functions run on the
// UI goroutine, so they must not block; answers arrive as chat.* events.
// Any of them may be nil.
type Backend struct {
	Send SendFunc
	// RequestContacts asks for the contact list (answered by chat.Contacts).
	RequestContacts func() error
	// StartChat asks to open a conversation (answered by chat.ChatStarted).
	StartChat func(chat.Contact) error
}

// Model is the root Bubble Tea model.
type Model struct {
	sidebar   sidebar
	viewport  viewport.Model
	input     textinput.Model
	focus     focusArea
	backend   Backend
	picker    picker
	pendingID string           // select this session as soon as it opens
	now       func() time.Time // the clock, for timestamps (replaceable in tests)
	newBelow  int              // messages that arrived below the view while scrolled up
	status    chat.Status
	providers []string
	width     int
	height    int

	accounts   []*account // one per bridge, in tab order
	active     int        // the account on screen, or -1
	background bool       // applying an event to an account that isn't on screen
	waiting    string     // status shown while there are no accounts

	settings         settingsWin
	settingsPath     string
	saveTheme        SaveThemeFunc
	settingsWarnings []string
}

// New creates a UI for a single backend (used by tests), shown as one
// account tab.
func New(backend Backend) Model {
	m := NewMulti("")
	m.addAccount(BridgeAdded{ID: "", Label: "sl-leap-chat-tui", Backend: backend})
	m.accounts[0].status = chat.Status{Detail: "starting…"}
	m.load(0)
	return m
}

// NewMulti creates a UI with no accounts yet; they come and go with
// BridgeAdded and BridgeRemoved. waiting is shown while there are none.
func NewMulti(waiting string) Model {
	in := textinput.New()
	in.Placeholder = "Type a message…"
	in.Prompt = "› "
	in.CharLimit = 1023 // the viewer's nearby chat limit
	in.Focus()

	return Model{
		sidebar:  newSidebar(),
		viewport: viewport.New(0, 0),
		input:    in,
		focus:    focusInput,
		picker:   newPicker(),
		now:      time.Now,
		active:   -1,
		waiting:  waiting,
		status:   chat.Status{Detail: waiting},
	}
}

func (m Model) Init() tea.Cmd {
	return textinput.Blink
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		m.refreshChat(true)
		return m, nil

	case BridgeAdded:
		m.addAccount(msg)
		return m, nil
	case BridgeRemoved:
		m.removeAccount(msg.ID)
		return m, nil
	case FromBridge:
		m.fromBridge(msg)
		return m, nil

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+left":
			m.switchAccount(m.active - 1)
			return m, nil
		case "ctrl+right":
			m.switchAccount(m.active + 1)
			return m, nil
		}
	}
	if m.handleChat(msg) {
		return m, nil
	}
	return m.updateInput(msg)
}

// handleChat applies a chat.* event to the account whose state is in the
// Model's fields (on screen, or in the background; see fromBridge).
func (m *Model) handleChat(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case chat.Providers:
		m.providers = msg.Names
	case chat.Status:
		m.status = msg
		if !msg.Connected {
			m.providers = nil
		}
		if m.sidebar.active == nil {
			m.refreshChat(false) // the empty state shows the status
		}
	case chat.Reset:
		m.sidebar.reset()
		m.refreshChat(true)
	case chat.SessionOpened:
		before := m.sidebar.active
		m.sidebar.addTab(msg.Session)
		if msg.Session.ID == m.pendingID {
			m.pendingID = ""
			m.sidebar.selectID(msg.Session.ID)
		}
		if m.sidebar.active != before {
			m.sidebar.active.Unread = 0
		}
		m.refreshChat(true)
	case chat.Contacts:
		m.picker.setContacts(msg)
	case chat.ChatStarted:
		m.chatStarted(msg)
	case chat.SessionClosed:
		before := m.sidebar.active
		m.sidebar.removeTab(msg.ID)
		if m.sidebar.active != before && m.sidebar.active != nil {
			m.sidebar.active.Unread = 0
		}
		m.refreshChat(true)
	case chat.MessageReceived:
		m.deliver(msg)
	case chat.HistoryLoaded:
		m.addHistory(msg)
	default:
		return false
	}
	return true
}

// updateInput handles keys and everything else for the account on screen.
func (m Model) updateInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "tab", "shift+tab":
			m.setFocus(1 - m.focus)
			return m, nil
		case "pgup", "pgdown", "ctrl+u", "ctrl+d":
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			if s := msg.String(); s == "pgup" || s == "ctrl+u" {
				m.revealAtTop()
			}
			m.syncBottom()
			return m, cmd
		case "ctrl+pgdown":
			m.gotoBottom()
			return m, nil
		case "ctrl+n":
			if m.picker.open {
				m.closePicker()
			} else {
				m.closeSettings(false)
				m.openPicker()
			}
			return m, nil
		case "ctrl+o":
			if !m.settings.open {
				m.openSettings()
				return m, nil
			}
		}

		if m.settings.open {
			return m.updateSettings(msg)
		}
		if m.picker.open {
			return m.updatePicker(msg)
		}

		if m.focus == focusSidebar {
			return m.updateSidebar(msg)
		}

		switch msg.String() {
		case "esc":
			m.setFocus(focusSidebar)
			return m, nil
		case "enter":
			m.send()
			return m, nil
		}
	}

	// Everything else (typing, cursor blink) goes to the input.
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) updateSidebar(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	changed := false
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "up", "k":
		changed = m.sidebar.move(-1)
	case "down", "j":
		changed = m.sidebar.move(1)
	case "home", "g":
		changed = m.sidebar.home()
	case "end", "G":
		changed = m.sidebar.end()
	case "enter", " ", "space":
		m.sidebar.toggle()
	case "left", "h":
		m.sidebar.collapse()
	case "right", "l":
		m.sidebar.expand()
	case "i", "/":
		m.setFocus(focusInput)
	}
	if changed {
		m.sidebar.active.Unread = 0
		m.refreshChat(true)
	}
	return m, nil
}

// ---- mouse ----

// rect is a screen region in terminal cells.
type rect struct{ x, y, w, h int }

func (r rect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

// Screen regions; these must match the boxes drawn in View.
func (m Model) sidebarRect() rect { return rect{0, m.top(), sidebarWidth, m.bodyHeight()} }
func (m Model) chatRect() rect    { return rect{sidebarWidth, m.top(), m.chatWidth(), m.bodyHeight() - 3} }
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
		if i, ok := m.themeAt(msg.Y - m.chatRect().y - 3); ok && isClick {
			m.chooseTheme(i)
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

func (m *Model) setFocus(f focusArea) {
	m.focus = f
	m.sidebar.focused = f == focusSidebar
	if f == focusInput {
		m.input.Focus()
	} else {
		m.input.Blur()
	}
}

// ---- sending & receiving ----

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

// ---- jump to latest ----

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
		if !m.viewport.AtBottom() && !ev.Backlog {
			m.newBelow++
		}
	case !ev.Backlog && !ev.Message.Self:
		t.Unread++
	}
}

// ---- layout & rendering ----

func (m Model) pane(focused bool) lipgloss.Style {
	if focused {
		return paneStyle.BorderForeground(accent)
	}
	return paneStyle
}

// bodyHeight is the panes' height: the total minus the account tabs and
// the help line.
func (m Model) bodyHeight() int { return max(m.height-1-m.top(), 6) }

func (m Model) chatWidth() int { return max(m.width-sidebarWidth, 20) }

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
		h = "↑↓ preview • enter save • esc cancel"
	} else if m.picker.open {
		h = "type to filter • ↑↓ select • enter start • esc cancel"
	} else if m.focus == focusSidebar {
		h = "↑↓/jk move • enter/space toggle group • ←→/hl fold • tab chat • ctrl+n new chat • q quit"
	} else {
		h = "enter send • tab focus • ctrl+←→ account • ctrl+n new chat • ctrl+pgdn latest • ctrl+c quit"
	}
	return subtleStyle.MaxWidth(m.width).Render(" " + h)
}

// ---- new conversation picker ----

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

func (m *Model) openPicker() {
	m.picker.show()
	m.input.Blur()
	if m.backend.RequestContacts == nil {
		m.picker.setContacts(chat.Contacts{Err: "starting conversations isn't available"})
		return
	}
	if err := m.backend.RequestContacts(); err != nil {
		m.picker.setContacts(chat.Contacts{Err: err.Error()})
	}
}

func (m *Model) closePicker() {
	if !m.picker.open {
		return
	}
	m.picker.hide()
	m.setFocus(m.focus)
}

func (m Model) updatePicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.closePicker()
		return m, nil
	case "up":
		m.picker.move(-1)
		return m, nil
	case "down":
		m.picker.move(1)
		return m, nil
	case "pgup":
		m.picker.move(-m.picker.height)
		return m, nil
	case "pgdown":
		m.picker.move(m.picker.height)
		return m, nil
	case "enter":
		m.startSelected()
		return m, nil
	}
	before := m.picker.filter.Value()
	var cmd tea.Cmd
	m.picker.filter, cmd = m.picker.filter.Update(msg)
	if m.picker.filter.Value() != before {
		m.picker.cursor, m.picker.offset = 0, 0
	}
	return m, cmd
}

// startSelected asks the backend to open a conversation with the selected
// contact.
func (m *Model) startSelected() {
	c, ok := m.picker.selected()
	if !ok || m.picker.starting || m.backend.StartChat == nil {
		return
	}
	if err := m.backend.StartChat(c); err != nil {
		m.picker.err = err.Error()
		return
	}
	m.picker.starting = true
	m.picker.err = ""
}

// chatStarted closes the picker and selects the new conversation, now or
// as soon as it opens.
func (m *Model) chatStarted(ev chat.ChatStarted) {
	if !m.picker.open {
		return
	}
	m.picker.starting = false
	if ev.Err != "" {
		m.picker.err = ev.Err
		return
	}
	m.closePicker()
	m.setFocus(focusInput)
	if ev.SessionID == "" {
		return // the backend can't tell; it appears in the list when ready
	}
	if m.sidebar.selectID(ev.SessionID) {
		m.sidebar.active.Unread = 0
		m.refreshChat(true)
	} else {
		m.pendingID = ev.SessionID
	}
}
