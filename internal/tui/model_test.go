package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"sl-leap-chat-tui/internal/chat"
)

// newSingle creates a UI for a single backend, shown as one account tab.
func newSingle(backend Backend) Model {
	m := NewMulti("")
	m.addAccount(BridgeAdded{ID: "", Label: "sl-leap-chat-tui", Backend: backend})
	m.accounts[0].status = chat.Status{Detail: "starting…"}
	m.load(0)
	return m
}

func update(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	for _, msg := range msgs {
		nm, _ := m.Update(msg)
		m = nm.(Model)
	}
	return m
}

func sizedModel(t *testing.T, send SendFunc) Model {
	t.Helper()
	m := update(t, newSingle(Backend{Send: send}), tea.WindowSizeMsg{Width: 80, Height: 24}, chat.Reset{})
	for _, s := range testSessions {
		m = update(t, m, chat.SessionOpened{Session: s})
	}
	return m
}

func click(t *testing.T, m Model, x, y int) Model {
	t.Helper()
	return update(t, m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
}

func TestUnreadCountsOnlyLiveMessagesFromOthers(t *testing.T) {
	m := sizedModel(t, nil)
	m = update(t, m,
		chat.HistoryLoaded{SessionID: "b1", Messages: []chat.Message{{Text: "old"}}},
		chat.MessageReceived{SessionID: "b1", Message: chat.Message{Text: "mine", Self: true}},
		chat.MessageReceived{SessionID: "b1", Message: chat.Message{Text: "new"}},
		chat.MessageReceived{SessionID: "nope", Message: chat.Message{Text: "dropped"}},
	)
	b1 := m.sidebar.tabByID("b1")
	if b1.Unread != 1 || len(b1.Messages) != 3 {
		t.Fatalf("unread = %d, messages = %d; want 1, 3", b1.Unread, len(b1.Messages))
	}
}

func TestSessionClosedRemovesTab(t *testing.T) {
	m := sizedModel(t, nil)
	m = update(t, m, chat.SessionClosed{ID: "top"})
	if m.sidebar.tabByID("top") != nil {
		t.Fatal("tab should be gone")
	}
	if m.sidebar.active == nil || m.sidebar.active.ID != "a1" {
		t.Fatalf("active = %v, want a1", m.sidebar.active)
	}
}

func TestHeaderShowsInterface(t *testing.T) {
	m := sizedModel(t, nil)
	header := func(m Model) string { return strings.Split(ansi.Strip(m.View()), "\n")[m.top()+1] }

	m = update(t, m, chat.Status{Connected: true}, chat.Providers{Names: []string{"localchat", "imapi"}})
	if h := header(m); !strings.Contains(h, "● viewer · imapi") {
		t.Fatalf("header = %q", h)
	}
	m = update(t, m, chat.Providers{Names: []string{"localchat", "uiscrape"}})
	if h := header(m); !strings.Contains(h, "● viewer · scrape") {
		t.Fatalf("header = %q", h)
	}
	m = update(t, m, chat.Providers{Names: []string{"localchat"}})
	if h := header(m); !strings.Contains(h, "● viewer") || strings.Contains(h, "·") {
		t.Fatalf("local-only header = %q", h)
	}
	m = update(t, m, chat.Providers{Names: []string{"localchat", "imapi"}}, chat.Status{Connected: false})
	if h := header(m); !strings.Contains(h, "○ offline") || strings.Contains(h, "imapi") {
		t.Fatalf("offline header = %q", h)
	}
}

func histMsgs(n int) []chat.Message {
	var out []chat.Message
	for i := range n {
		out = append(out, chat.Message{Author: "A", Text: fmt.Sprintf("h%02d", i)})
	}
	return out
}

// visible is what the chat viewport currently shows.
func visible(m Model) string { return ansi.Strip(m.viewport.View()) }

// The help line mentions the settings key, and fits a 90-column terminal.
func TestHelpLineShowsSettings(t *testing.T) {
	m := update(t, newSingle(Backend{}), tea.WindowSizeMsg{Width: 90, Height: 24})
	for _, focus := range []focusArea{focusInput, focusSidebar} {
		m.setFocus(focus)
		h := ansi.Strip(m.helpLine())
		if !strings.Contains(h, "ctrl+o settings") || !strings.HasSuffix(h, "quit") || ansi.StringWidth(h) > 90 {
			t.Errorf("focus %v: help line %q (%d wide)", focus, h, ansi.StringWidth(h))
		}
	}
}
