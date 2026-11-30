package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"sl-leap-chat-tui/internal/chat"
)

func TestAccountTabs(t *testing.T) {
	var sentA, sentB []string
	m := update(t, NewMulti("Waiting for a logged-in viewer"), tea.WindowSizeMsg{Width: 90, Height: 24})
	if !strings.Contains(ansi.Strip(m.View()), "Waiting for a logged-in viewer") {
		t.Fatalf("no accounts: should be waiting:\n%s", ansi.Strip(m.View()))
	}

	m = update(t, m,
		BridgeAdded{ID: "a", Label: "Alice", Backend: Backend{Send: func(id, s string) error { sentA = append(sentA, s); return nil }}},
		BridgeAdded{ID: "b", Label: "Bob", Backend: Backend{Send: func(id, s string) error { sentB = append(sentB, s); return nil }}},
		FromBridge{"a", chat.SessionOpened{Session: chat.Session{ID: "local", Name: "Local Chat A", Kind: chat.KindLocal}}},
		FromBridge{"b", chat.SessionOpened{Session: chat.Session{ID: "local", Name: "Local Chat B", Kind: chat.KindLocal}}},
		FromBridge{"b", chat.SessionOpened{Session: chat.Session{ID: "im:x", Name: "Xavier", Kind: chat.KindIM}}},
	)
	top := func(m Model) string { return strings.Split(ansi.Strip(m.View()), "\n")[0] }
	if v := ansi.Strip(m.View()); !strings.Contains(top(m), "Alice") || !strings.Contains(top(m), "Bob") || !strings.Contains(v, "Local Chat A") || strings.Contains(v, "Xavier") {
		t.Fatalf("Alice should be on screen with both tabs:\n%s", v)
	}

	// Messages for the account that isn't on screen count as unread there
	// and don't touch the screen.
	before := m.viewport.View()
	m = update(t, m, FromBridge{"b", chat.MessageReceived{SessionID: "im:x", Message: chat.Message{Author: "X", Text: "hi bob"}}})
	if m.viewport.View() != before || !strings.Contains(top(m), "Bob ●1") {
		t.Fatalf("background message: tabs = %q", top(m))
	}

	// ctrl+right switches to Bob, with his own conversations and sends.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlRight})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Xavier") || strings.Contains(v, "Local Chat A") {
		t.Fatalf("Bob should be on screen:\n%s", v)
	}
	m.input.SetValue("from bob")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(sentB) != 1 || len(sentA) != 0 {
		t.Fatalf("sentA = %v, sentB = %v", sentA, sentB)
	}

	// ctrl+right at the last tab stays; ctrl+left goes back; clicking a tab
	// switches too.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlRight})
	if m.active != 1 {
		t.Fatal("ctrl+right past the last tab should stay")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlLeft})
	if m.active != 0 || !strings.Contains(ansi.Strip(m.View()), "Local Chat A") {
		t.Fatal("ctrl+left should go back to Alice")
	}
	_, rects := m.accountTabs()
	m = click(t, m, rects[1].x+1, 0)
	if m.active != 1 {
		t.Fatal("clicking Bob's tab should switch to him")
	}

	// The account on screen going away puts the other one on screen;
	// the last one going away leaves the waiting screen.
	m = update(t, m, BridgeRemoved{ID: "b"})
	if m.active != 0 || len(m.accounts) != 1 || !strings.Contains(ansi.Strip(m.View()), "Local Chat A") {
		t.Fatalf("after removing Bob: active = %d", m.active)
	}
	m = update(t, m, BridgeRemoved{ID: "a"})
	if m.active != -1 || !strings.Contains(ansi.Strip(m.View()), "Waiting for a logged-in viewer") {
		t.Fatal("no accounts left: should be waiting again")
	}
}
