package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"sl-leap-chat-tui/internal/chat"
)

func pickerModel(t *testing.T) (Model, *[]chat.Contact, *int) {
	t.Helper()
	var started []chat.Contact
	requests := 0
	m := update(t, newSingle(Backend{
		Send:            func(string, string) error { return nil },
		RequestContacts: func() error { requests++; return nil },
		StartChat:       func(c chat.Contact) error { started = append(started, c); return nil },
	}), tea.WindowSizeMsg{Width: 80, Height: 24}, chat.Reset{})
	for _, s := range testSessions {
		m = update(t, m, chat.SessionOpened{Session: s})
	}
	return m, &started, &requests
}

var testContacts = []chat.Contact{
	{Kind: chat.ContactFriend, ID: "f1", Name: "Alice Resident", Online: true},
	{Kind: chat.ContactFriend, ID: "f2", Name: "Gwen Saltmarsh"},
	{Kind: chat.ContactGroup, ID: "g1", Name: "Builders Guild"},
	{Kind: chat.ContactNearby, ID: "n1", Name: "finn.holloway"},
}

func TestPickerStartsChatAndSelectsIt(t *testing.T) {
	m, started, requests := pickerModel(t)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlN})
	if !m.picker.open || *requests != 1 || !strings.Contains(ansi.Strip(m.View()), "Loading contacts") {
		t.Fatalf("open = %v, requests = %d", m.picker.open, *requests)
	}
	m = update(t, m, chat.Contacts{List: testContacts})
	v := ansi.Strip(m.View())
	for _, want := range []string{"FRIENDS (2)", "Alice Resident", "GROUPS (1)", "NEARBY (1)", "finn.holloway"} {
		if !strings.Contains(v, want) {
			t.Fatalf("picker lacks %q:\n%s", want, v)
		}
	}

	// Typing filters; enter starts the selection.
	for _, r := range "build" {
		m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if v := m.picker.visible(); len(v) != 1 || v[0].ID != "g1" {
		t.Fatalf("filtered = %+v", v)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(*started) != 1 || (*started)[0].ID != "g1" {
		t.Fatalf("started = %+v", *started)
	}

	// The answer names a session that opens a moment later: it's selected
	// when it appears.
	m = update(t, m, chat.ChatStarted{SessionID: "grp:new"})
	if m.picker.open || m.focus != focusInput {
		t.Fatal("picker should close and the chat bar get focus")
	}
	m = update(t, m, chat.SessionOpened{Session: chat.Session{ID: "grp:new", Name: "Builders Guild", Kind: chat.KindGroup}})
	if m.sidebar.active == nil || m.sidebar.active.ID != "grp:new" {
		t.Fatalf("active = %v", m.sidebar.active)
	}

	// Starting a chat that's already open selects it straight away.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlN}, chat.Contacts{List: testContacts}, tea.KeyMsg{Type: tea.KeyEnter})
	m = update(t, m, chat.ChatStarted{SessionID: "a2"})
	if m.sidebar.active.ID != "a2" {
		t.Fatalf("active = %v", m.sidebar.active.ID)
	}
}

func TestPickerMouseErrorsAndEscape(t *testing.T) {
	m, started, _ := pickerModel(t)

	// The sidebar's "New chat" line opens it.
	r := m.newChatRect()
	if row := []rune(strings.Split(ansi.Strip(m.View()), "\n")[r.y]); !strings.Contains(string(row[r.x:r.x+r.w]), "New chat") {
		t.Fatalf("New chat not drawn at its rect: %q", string(row))
	}
	m = click(t, m, r.x+2, r.y)
	if !m.picker.open {
		t.Fatal("clicking New chat should open the picker")
	}
	m = update(t, m, chat.Contacts{List: testContacts})

	// Clicking a contact starts it: list line 0 is the FRIENDS header, 4 rows
	// below the chat pane's top, so Gwen is 2 rows further down.
	m = click(t, m, sidebarWidth+6, m.chatRect().y+6)
	if len(*started) != 1 || (*started)[0].ID != "f2" {
		t.Fatalf("started = %+v", *started)
	}

	// A failure is shown and the picker stays open.
	m = update(t, m, chat.ChatStarted{Err: "the viewer said no"})
	if !m.picker.open || !strings.Contains(ansi.Strip(m.View()), "the viewer said no") {
		t.Fatal("error should be shown in the picker")
	}

	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.picker.open {
		t.Fatal("esc should close the picker")
	}
}
