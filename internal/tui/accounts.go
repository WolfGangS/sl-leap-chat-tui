package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"sl-leap-chat-tui/internal/chat"
)

// The TUI can be connected to several bridges at once, one per logged-in
// viewer, shown as tabs across the top. Each keeps its own conversations;
// the one on screen is "active", and its state lives in the Model's fields
// while the others' wait in their account.

// BridgeAdded tells the UI about a bridge (or a new label for one).
type BridgeAdded struct {
	ID      string // e.g. the socket path
	Label   string // e.g. "Ally (Alice Resident)"
	Backend Backend
}

// BridgeRemoved tells the UI a bridge has gone (its viewer quit).
type BridgeRemoved struct{ ID string }

// FromBridge carries a chat.* event from one bridge.
type FromBridge struct {
	ID  string
	Msg tea.Msg
}

// account is the per-bridge part of the UI state.
type account struct {
	id, label string
	backend   Backend
	sidebar   sidebar
	status    chat.Status
	providers []string
	pendingID string
	newBelow  int
}

// save stores the on-screen state into the active account.
func (m *Model) save() {
	if m.active < 0 || m.active >= len(m.accounts) {
		return
	}
	a := m.accounts[m.active]
	a.backend, a.sidebar, a.status, a.providers = m.backend, m.sidebar, m.status, m.providers
	a.pendingID, a.newBelow = m.pendingID, m.newBelow
}

// load makes account i the one whose state is in the Model's fields.
func (m *Model) load(i int) {
	m.active = i
	if i < 0 || i >= len(m.accounts) {
		m.active = -1
		m.backend, m.sidebar, m.providers, m.pendingID, m.newBelow = Backend{}, newSidebar(), nil, "", 0
		m.status = chat.Status{Detail: m.waiting}
	} else {
		a := m.accounts[i]
		m.backend, m.sidebar, m.status, m.providers = a.backend, a.sidebar, a.status, a.providers
		m.pendingID, m.newBelow = a.pendingID, a.newBelow
	}
	m.sidebar.setSize(sidebarWidth-4, m.bodyHeight()-3)
}

func (m *Model) accountIndex(id string) int {
	for i, a := range m.accounts {
		if a.id == id {
			return i
		}
	}
	return -1
}

func (m *Model) addAccount(ev BridgeAdded) {
	if i := m.accountIndex(ev.ID); i >= 0 {
		m.accounts[i].label = ev.Label
		return
	}
	a := &account{id: ev.ID, label: ev.Label, backend: ev.Backend, sidebar: newSidebar(),
		status: chat.Status{Detail: "connecting…"}}
	m.accounts = append(m.accounts, a)
	if m.active < 0 {
		m.load(0)
		m.refreshChat(true)
	}
}

func (m *Model) removeAccount(id string) {
	i := m.accountIndex(id)
	if i < 0 {
		return
	}
	wasActive := i == m.active
	if !wasActive {
		m.save()
	}
	m.accounts = append(m.accounts[:i], m.accounts[i+1:]...)
	switch {
	case wasActive:
		m.closePicker()
		m.load(min(i, len(m.accounts)-1))
		m.refreshChat(true)
	case i < m.active:
		m.active--
	}
}

// switchAccount puts account i on screen.
func (m *Model) switchAccount(i int) {
	if i < 0 || i >= len(m.accounts) || i == m.active {
		return
	}
	m.save()
	m.closePicker()
	m.load(i)
	if m.sidebar.active != nil {
		m.sidebar.active.Unread = 0
	}
	m.refreshChat(true)
}

// fromBridge applies an event to its account: directly if it's on screen,
// otherwise to its stored state, without touching the screen.
func (m *Model) fromBridge(ev FromBridge) {
	i := m.accountIndex(ev.ID)
	switch {
	case i < 0:
		return
	case i == m.active:
		m.handleChat(ev.Msg)
		return
	}
	switch ev.Msg.(type) {
	case chat.Contacts, chat.ChatStarted:
		return // answers for the picker, which belongs to the account on screen
	}
	m.save()
	prev := m.active
	m.load(i)
	m.background = true
	m.handleChat(ev.Msg)
	m.background = false
	m.save()
	m.load(prev)
}

// unread totals an account's unread messages.
func (m Model) unread(i int) int {
	sb := m.sidebar
	if i != m.active {
		sb = m.accounts[i].sidebar
	}
	n := 0
	for _, t := range sb.allTabs() {
		n += t.Unread
	}
	return n
}

// top is the number of screen rows above the panes (the account tabs).
func (m Model) top() int { return 1 }

// accountTabs renders the tab row and where each tab is.
func (m Model) accountTabs() (string, []rect) {
	if len(m.accounts) == 0 {
		return subtleStyle.Render(" sl-leap-chat-tui · no viewers yet"), nil
	}
	var b strings.Builder
	var rects []rect
	x := 0
	for i, a := range m.accounts {
		label := " " + a.label + " "
		if n := m.unread(i); n > 0 && i != m.active {
			label += fmt.Sprintf("●%d ", n)
		}
		style := accountTabStyle
		if i == m.active {
			style = activeAccountTabStyle
		}
		cell := style.Render(label)
		w := lipgloss.Width(cell)
		rects = append(rects, rect{x, 0, w, 1})
		b.WriteString(cell)
		x += w
		if i < len(m.accounts)-1 {
			b.WriteString(subtleStyle.Render("│"))
			x++
		}
	}
	return lipgloss.NewStyle().MaxWidth(m.width).Render(b.String()), rects
}

// clickAccountTab switches to the tab at screen column x of the top row.
func (m *Model) clickAccountTab(x int) {
	_, rects := m.accountTabs()
	for i, r := range rects {
		if r.contains(x, 0) {
			m.switchAccount(i)
			return
		}
	}
}
