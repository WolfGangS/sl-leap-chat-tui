package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"sl-leap-chat-tui/internal/chat"
)

func TestSendLeavesEchoToBackendAndKeepsTextOnError(t *testing.T) {
	var sent []string
	fail := false
	m := sizedModel(t, func(id, text string) error {
		if fail {
			return errors.New("offline")
		}
		sent = append(sent, id+":"+text)
		return nil
	})
	m.input.SetValue("hi")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(sent) != 1 || sent[0] != "top:hi" {
		t.Fatalf("sent = %v", sent)
	}
	if len(m.sidebar.active.Messages) != 0 {
		t.Fatal("the UI must not add sent messages itself; the backend echoes them")
	}
	if m.input.Value() != "" {
		t.Fatal("input should clear after a successful send")
	}

	fail = true
	m.input.SetValue("again")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.input.Value() != "again" {
		t.Fatal("input should be kept when sending fails")
	}
	if msgs := m.sidebar.active.Messages; len(msgs) != 1 || !msgs[0].System {
		t.Fatalf("expected one system error message, got %+v", msgs)
	}
}

func TestHistoryShowsLastTenThenRevealsOnScrollUp(t *testing.T) {
	m := sizedModel(t, nil) // "top" is active
	m = update(t, m, chat.HistoryLoaded{SessionID: "top", Messages: histMsgs(50)})

	v := visible(m)
	if !strings.Contains(v, "↑ 40 older messages") || !strings.Contains(v, "h40") || strings.Contains(v, "h39") {
		t.Fatalf("initial view should show the last 10 messages and a marker:\n%s", v)
	}

	// Scrolling up at the top reveals 20 more and keeps h40 in view.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
	v = visible(m)
	if !strings.Contains(m.viewport.View(), "h40") || m.sidebar.active.Hidden != 20 {
		t.Fatalf("after one scroll: hidden = %d, view:\n%s", m.sidebar.active.Hidden, v)
	}
	if m.viewport.AtTop() {
		t.Fatal("revealed messages should be above the view, not jump to them")
	}

	// Keep scrolling up (the wheel moves 3 lines): it reaches the start,
	// and the marker goes away.
	for range 40 {
		m = update(t, m, tea.MouseMsg{X: sidebarWidth + 5, Y: 5, Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	}
	if m.sidebar.active.Hidden != 0 || !strings.Contains(visible(m), "h00") || strings.Contains(visible(m), "older messages") {
		t.Fatalf("hidden = %d, view:\n%s", m.sidebar.active.Hidden, visible(m))
	}
}

func TestHistoryDoesNotCountAsUnreadOrRevealByItself(t *testing.T) {
	m := sizedModel(t, nil)
	m = update(t, m, chat.HistoryLoaded{SessionID: "b1", Messages: histMsgs(30)})
	b1 := m.sidebar.tabByID("b1")
	if b1.Unread != 0 || b1.Hidden != 20 {
		t.Fatalf("unread = %d, hidden = %d", b1.Unread, b1.Hidden)
	}
	// Switching to the tab shows the newest 10, at the bottom.
	m.setFocus(focusSidebar)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("G")})
	if m.sidebar.active != b1 || b1.Hidden != 20 || !strings.Contains(visible(m), "h29") {
		t.Fatalf("hidden = %d, view:\n%s", b1.Hidden, visible(m))
	}
}

func TestTimestampShowsDateWhenOlderThanADay(t *testing.T) {
	now := time.Date(2026, 11, 29, 18, 0, 0, 0, time.Local)
	cases := map[time.Time]string{
		now.Add(-time.Hour):                                "17:00",
		now.Add(-23 * time.Hour):                           "19:00", // yesterday, but within a day
		now.Add(-25 * time.Hour):                           "26/11/28 17:00",
		time.Date(2025, 1, 2, 3, 4, 0, 0, time.Local):      "25/01/02 03:04",
		time.Date(2026, 11, 29, 17, 59, 30, 0, time.Local): "17:59",
		{}: "--:--",
	}
	for in, want := range cases {
		if got := timestamp(in, now); got != want {
			t.Errorf("timestamp(%v) = %q, want %q", in, got, want)
		}
	}

	// And in the rendered chat.
	m := sizedModel(t, nil)
	m.now = func() time.Time { return now }
	m = update(t, m, chat.HistoryLoaded{SessionID: "top", Messages: []chat.Message{
		{Author: "A", Text: "old", Time: time.Date(2025, 6, 7, 8, 9, 0, 0, time.Local)},
		{Author: "A", Text: "new", Time: now.Add(-time.Minute)},
	}})
	v := visible(m)
	if !strings.Contains(v, "25/06/07 08:09 A old") || !strings.Contains(v, "17:59 A new") {
		t.Fatalf("view:\n%s", v)
	}
}

func TestJumpToLatest(t *testing.T) {
	m := sizedModel(t, nil)
	m = update(t, m, chat.HistoryLoaded{SessionID: "top", Messages: histMsgs(60)})
	drawnAt := func(m Model) string {
		r := m.jumpButtonRect()
		row := []rune(strings.Split(ansi.Strip(m.View()), "\n")[r.y])
		return string(row[r.x : r.x+r.w])
	}
	if m.showJump() || strings.Contains(ansi.Strip(m.View()), "Latest") {
		t.Fatal("no button while the newest message is in view")
	}

	// Scroll up until the newest message is out of view.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyPgUp}, tea.KeyMsg{Type: tea.KeyPgUp})
	if !m.showJump() || drawnAt(m) != " ↓ Latest " {
		t.Fatalf("button = %q (shown %v)", drawnAt(m), m.showJump())
	}

	// New messages below are counted, and the view stays put.
	m = update(t, m,
		chat.MessageReceived{SessionID: "top", Message: chat.Message{Text: "n1"}},
		chat.MessageReceived{SessionID: "top", Message: chat.Message{Text: "n2"}})
	if got := drawnAt(m); got != " ↓ 2 new " || m.viewport.AtBottom() {
		t.Fatalf("button = %q, at bottom %v", got, m.viewport.AtBottom())
	}

	// Clicking it goes to the bottom, and it disappears.
	r := m.jumpButtonRect()
	m = click(t, m, r.x+1, r.y)
	if !m.viewport.AtBottom() || m.showJump() || m.newBelow != 0 {
		t.Fatal("clicking the button should go to the newest message")
	}

	// ctrl+pgdown does the same.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyPgUp}, tea.KeyMsg{Type: tea.KeyPgUp})
	if !m.showJump() {
		t.Fatal("should be scrolled up")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlPgDown})
	if !m.viewport.AtBottom() || m.showJump() {
		t.Fatal("ctrl+pgdown should go to the newest message")
	}

	// Scrolling back down by hand also clears the count.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyPgUp},
		chat.MessageReceived{SessionID: "top", Message: chat.Message{Text: "n3"}})
	for range 10 {
		m = update(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	}
	if m.newBelow != 0 || m.showJump() {
		t.Fatalf("newBelow = %d after scrolling to the bottom", m.newBelow)
	}
}
