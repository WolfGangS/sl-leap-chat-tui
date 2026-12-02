// Package tui implements the terminal UI: a grouped tab list on the left and
// a chat pane with an input bar on the right.
//
// The UI is fed by a backend through chat.* events sent with
// (*tea.Program).Send (chat.Reset, chat.SessionOpened, chat.SessionClosed,
// chat.MessageReceived, chat.Status), and reports what the user types
// through the SendFunc passed to New.
package tui

import (
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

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
	modules          []ModuleOption
	toggleModule     ToggleModuleFunc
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
	case ModuleFailed:
		m.moduleFailed(msg)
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

func (r rect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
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
